package sources

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"testing"
)

func TestRipplingProvider(t *testing.T) {
	if got := NewRippling(nil).Provider(); got != "rippling" {
		t.Errorf("Provider() = %q, want %q", got, "rippling")
	}
}

func ripplingDetail(uuid, name, role string) string {
	return `{
		"uuid": "` + uuid + `",
		"name": "` + name + `",
		"url": "https://ats.rippling.com/acme/jobs/` + uuid + `",
		"createdOn": "2026-03-11T09:37:20.990000-07:00",
		"description": {
			"company": "<p>About Acme boilerplate.</p>",
			"role": "` + role + `"
		}
	}`
}

func TestRipplingFetchListsAndFetchesDetail(t *testing.T) {
	// Detail routes must precede the list route: the list URL ends in /jobs and the
	// detail URLs are /jobs/<uuid>, so the more specific matches come first.
	fake := (&routedHTTP{}).
		route("/jobs/U1", ripplingDetail("U1", "Backend Engineer", "<h3>Role</h3><p>Build the backend.</p>")).
		route("/jobs/U2", ripplingDetail("U2", "Remote SRE", "<p>Keep things up.</p>")).
		route("/board/acme/jobs", `[
			{"uuid": "U1", "name": "Backend Engineer", "url": "https://ats.rippling.com/acme/jobs/U1", "workLocation": {"label": "London, United Kingdom"}},
			{"uuid": "U2", "name": "Remote SRE", "url": "https://ats.rippling.com/acme/jobs/U2", "workLocation": {"label": "Remote"}}
		]`)

	jobs, err := NewRippling(fake).Fetch(context.Background(), CompanyEntry{
		Company: "Acme", Provider: "rippling", Board: "acme",
	})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if len(jobs) != 2 {
		t.Fatalf("len(jobs) = %d, want 2", len(jobs))
	}

	byID := map[string]Job{}
	for _, j := range jobs {
		byID[j.ExternalID] = j
	}
	j, ok := byID["U1"]
	if !ok {
		t.Fatal("job U1 missing")
	}
	if j.Title != "Backend Engineer" {
		t.Errorf("Title = %q", j.Title)
	}
	if j.URL != "https://ats.rippling.com/acme/jobs/U1" {
		t.Errorf("URL = %q", j.URL)
	}
	if j.Location != "London, United Kingdom" {
		t.Errorf("Location = %q, want the workLocation label", j.Location)
	}
	if !strings.Contains(j.Description, "Build the backend.") {
		t.Errorf("Description missing the role body, got %q", j.Description)
	}
	if strings.Contains(j.Description, "boilerplate") {
		t.Errorf("Description should exclude the company boilerplate, got %q", j.Description)
	}
	if j.Remote {
		t.Error("Remote = true for a London role, want false")
	}
	if j.PostedAt == nil || j.PostedAt.UTC().Year() != 2026 {
		t.Errorf("PostedAt = %v, want parsed createdOn (2026)", j.PostedAt)
	}
	if !byID["U2"].Remote {
		t.Error("U2 workLocation=Remote should infer Remote = true")
	}
}

// Only the platform's own 404 says a posting is gone. A detail the crawl could not read is
// marked, or a host that lists the board and refuses its details would report every posting as
// taken down and the stale-job sweep would close them.
func TestRipplingFetchMarksAnUnreadDetailAndDropsAGoneOne(t *testing.T) {
	// U3 has no detail route, so its detail fetch fails like a lost connection.
	fake := (&routedHTTP{}).
		route("/jobs/U1", ripplingDetail("U1", "Engineer", "<p>Work.</p>")).
		routeErr("/jobs/U2", &StatusError{Method: http.MethodGet, Code: http.StatusNotFound}).
		route("/board/acme/jobs", `[
			{"uuid": "U1", "name": "Engineer", "url": "https://ats.rippling.com/acme/jobs/U1", "workLocation": {"label": "Berlin"}},
			{"uuid": "U2", "name": "Gone", "url": "https://ats.rippling.com/acme/jobs/U2", "workLocation": {"label": "Berlin"}},
			{"uuid": "U3", "name": "Unread", "url": "https://ats.rippling.com/acme/jobs/U3", "workLocation": {"label": "Berlin"}}
		]`)

	jobs, err := NewRippling(fake).Fetch(context.Background(), CompanyEntry{
		Company: "Acme", Provider: "rippling", Board: "acme",
	})
	if err != nil {
		t.Fatalf("Fetch should not abort the board on a failed detail: %v", err)
	}
	if read := readPostings(jobs); len(read) != 1 || read[0].ExternalID != "U1" {
		t.Errorf("read = %v, want only U1", read)
	}
	if markers := unreadableMarkers(jobs); len(markers) != 1 || markers[0].ExternalID != "U3" {
		t.Errorf("unreadable markers = %v, want one for U3", markers)
	}
}

// ripplingWalled is the first host behind a Cloudflare challenge: every request to it is refused.
func ripplingWalled() *routedHTTP {
	return (&routedHTTP{}).routeErr("ats.rippling.com/api/", &StatusError{
		Method: http.MethodGet, Code: http.StatusForbidden, Challenge: true,
	})
}

// The details must come from the legacy host too: the wall covers the whole first host, so one
// asked there would come back as an unreadable marker.
func TestRipplingFetchReadsTheLegacyHostWhenRefused(t *testing.T) {
	const legacy = "api.rippling.com/platform/api/ats/v1/board/acme/jobs"
	fake := ripplingWalled().
		route(legacy+"/U1", ripplingDetail("U1", "Engineer", "<p>Work.</p>")).
		route(legacy, `[
			{"uuid": "U1", "name": "Engineer", "url": "https://ats.rippling.com/acme/jobs/U1", "workLocation": {"label": "Berlin"}}
		]`)

	jobs, err := NewRippling(fake).Fetch(context.Background(), CompanyEntry{
		Company: "Acme", Provider: "rippling", Board: "acme",
	})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	read := readPostings(jobs)
	if len(read) != 1 || len(jobs) != 1 {
		t.Fatalf("jobs = %+v, want U1 read in full", jobs)
	}
	if j := read[0]; j.ExternalID != "U1" || j.URL != "https://ats.rippling.com/acme/jobs/U1" || !strings.Contains(j.Description, "Work.") {
		t.Errorf("job = %+v, want U1 under its usual id and URL, with its body", j)
	}
}

// The legacy host never had the boards of the newer ATS, and it may be switched off itself, so
// neither its 404 nor its missing DNS name is the board's end. Both must stay out of the error:
// cmd/quality-audit reads "status 404" and "no such host" there as a gone board.
func TestRipplingFetchErrorWhenBothHostsFail(t *testing.T) {
	status := func(code int) error { return &StatusError{Method: http.MethodGet, Code: code} }
	for _, tc := range []struct {
		name   string
		legacy error
		want   int
	}{
		{"legacy host lacks the board", status(http.StatusNotFound), http.StatusForbidden},
		{
			"legacy host does not resolve",
			fmt.Errorf("sources: GET failed after 3 attempts: %w", &net.DNSError{Err: "no such host", Name: "api.rippling.com", IsNotFound: true}),
			http.StatusForbidden,
		},
		{"legacy host fails too", status(http.StatusTooManyRequests), http.StatusTooManyRequests},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := ripplingWalled().routeErr("api.rippling.com/", tc.legacy)
			_, err := NewRippling(fake).Fetch(context.Background(), CompanyEntry{Provider: "rippling", Board: "acme"})
			var se *StatusError
			if !errors.As(err, &se) || se.Code != tc.want {
				t.Fatalf("err = %v, want status %d", err, tc.want)
			}
			for _, gone := range []string{"status 404", "no such host"} {
				if strings.Contains(err.Error(), gone) {
					t.Errorf("err = %q, must not read as a gone board", err)
				}
			}
		})
	}
}

// Every other answer is the first host's own: a 404 is a missing board, a 429 a pace to keep.
func TestRipplingFetchFallsBackOnlyWhenRefused(t *testing.T) {
	for _, code := range []int{http.StatusNotFound, http.StatusTooManyRequests, http.StatusInternalServerError} {
		t.Run(strconv.Itoa(code), func(t *testing.T) {
			fake := (&routedHTTP{}).
				routeErr("ats.rippling.com/api/", &StatusError{Method: http.MethodGet, Code: code}).
				route("api.rippling.com/", `[]`)
			_, err := NewRippling(fake).Fetch(context.Background(), CompanyEntry{Provider: "rippling", Board: "acme"})
			var se *StatusError
			if !errors.As(err, &se) || se.Code != code {
				t.Fatalf("err = %v, want the first host's own status %d", err, code)
			}
		})
	}
}
