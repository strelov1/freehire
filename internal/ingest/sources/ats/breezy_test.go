package ats

import (
	"context"
	"strings"
	"testing"

	"github.com/strelov1/freehire/internal/ingest/sources/kit"
)

func TestBreezyProvider(t *testing.T) {
	if got := NewBreezy(nil).Provider(); got != "breezy" {
		t.Errorf("Provider() = %q, want %q", got, "breezy")
	}
}

// jobPostingHTML is a position page carrying the schema.org JobPosting ld+json block
// Breezy server-renders; the adapter reads only the description from it.
func jobPostingHTML(title, desc string) string {
	return `<html><head><script type="application/ld+json">` +
		`{"@context":"https://schema.org/","@type":"JobPosting","title":"` + title +
		`","description":"` + desc + `","datePosted":"2025-01-14"}` +
		`</script></head><body>page</body></html>`
}

// A listing fetch failure must abort the whole Fetch, never return a partial result as
// success — the property TestBreezyMarkers' fullBoardListing claim rests on. An unrouted
// fake (no /json route) fails exactly as a real listing error would.
func TestBreezyFetchPropagatesAListingError(t *testing.T) {
	fake := &pageHTTP{}
	if _, err := NewBreezy(fake).Fetch(context.Background(), kit.CompanyEntry{Board: "acme"}); err == nil {
		t.Fatal("Fetch succeeded despite a listing error")
	}
}

// Breezy server-renders; the adapter reads only the description from it.

func TestBreezyFetchListsAndFetchesDetail(t *testing.T) {
	fake := (&pageHTTP{}).
		route("/p/52-senior-designer", jobPostingHTML("Senior Designer", "<p>Do the design.</p>")).
		route("/p/53-remote-engineer", jobPostingHTML("Remote Engineer", "<p>Work anywhere.</p>")).
		route("/json", `[
			{"id": "52", "name": "Senior Designer",
			 "url": "https://acme.breezy.hr/p/52-senior-designer",
			 "location": {"city": "Yerevan", "country": {"name": "Armenia", "id": "AM"}, "is_remote": false},
			 "type": {"id": "fullTime", "name": "Full-Time"},
			 "published_date": "2025-01-14T00:20:37.073Z"},
			{"id": "53", "name": "Remote Engineer",
			 "url": "https://acme.breezy.hr/p/53-remote-engineer",
			 "location": {"city": "", "country": {"name": "", "id": ""}, "is_remote": true},
			 "type": {"name": "Full-Time"},
			 "published_date": "2025-02-01T00:00:00.000Z"}
		]`)

	jobs, err := NewBreezy(fake).Fetch(context.Background(), kit.CompanyEntry{
		Company: "Acme", Provider: "breezy", Board: "acme",
	})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if len(jobs) != 2 {
		t.Fatalf("len(jobs) = %d, want 2", len(jobs))
	}

	byID := map[string]kit.Job{}
	for _, j := range jobs {
		byID[j.ExternalID] = j
	}
	j, ok := byID["52"]
	if !ok {
		t.Fatal("job 52 missing")
	}
	if j.Title != "Senior Designer" {
		t.Errorf("Title = %q", j.Title)
	}
	if j.URL != "https://acme.breezy.hr/p/52-senior-designer" {
		t.Errorf("URL = %q, want the position page url from the list", j.URL)
	}
	if j.Location != "Yerevan, Armenia" {
		t.Errorf("Location = %q, want city/country joined from the list", j.Location)
	}
	if !strings.Contains(j.Description, "Do the design.") {
		t.Errorf("Description = %q, want the JSON-LD description", j.Description)
	}
	if j.Remote {
		t.Error("Remote = true, want false from list is_remote")
	}
	if j.PostedAt == nil || j.PostedAt.UTC().Year() != 2025 {
		t.Errorf("PostedAt = %v, want parsed published_date (2025)", j.PostedAt)
	}

	r := byID["53"]
	if !r.Remote {
		t.Error("job 53 is_remote=true should set Remote = true")
	}
	if r.Location != "" {
		t.Errorf("job 53 Location = %q, want empty (no city/country)", r.Location)
	}
}

// A page that answered but carries no JobPosting yields no description, so the posting is
// still not stored — but it is MARKED rather than dropped. The one cause that would explain an
// empty page across a whole board is Breezy changing its markup, and reading that as "every
// posting is gone" is a mass-close of a live board.
func TestBreezyPositionWithoutDescriptionIsMarkedNotDropped(t *testing.T) {
	fake := (&pageHTTP{}).
		route("/p/52-designer", jobPostingHTML("Designer", "<p>Real work.</p>")).
		route("/p/53-broken", `<html><head></head><body>no job posting here</body></html>`).
		route("/json", `[
			{"id": "52", "name": "Designer", "url": "https://acme.breezy.hr/p/52-designer",
			 "location": {"city": "Berlin", "country": {"name": "Germany"}, "is_remote": false},
			 "published_date": "2025-01-14T00:00:00.000Z"},
			{"id": "53", "name": "Broken", "url": "https://acme.breezy.hr/p/53-broken",
			 "location": {"city": "Berlin", "country": {"name": "Germany"}, "is_remote": false},
			 "published_date": "2025-01-14T00:00:00.000Z"}
		]`)

	jobs, err := NewBreezy(fake).Fetch(context.Background(), kit.CompanyEntry{
		Company: "Acme", Provider: "breezy", Board: "acme",
	})
	if err != nil {
		t.Fatalf("Fetch should not abort the board on one description-less detail: %v", err)
	}
	read := readPostings(jobs)
	if len(read) != 1 || read[0].ExternalID != "52" {
		t.Fatalf("read = %v, want only 52", read)
	}
	markers := unreadableMarkers(jobs)
	if len(markers) != 1 || markers[0].ExternalID != "53" {
		t.Fatalf("unreadable markers = %v, want one for 53", markers)
	}
}

// Boards that no longer emit the JobPosting ld+json still server-render the body in
// <div class="description">; that posting must be read, not marked unreadable.
func TestBreezyFallsBackToTheDescriptionDiv(t *testing.T) {
	fake := (&pageHTTP{}).
		route("/p/54-analyst", `<html><head><title>Analyst at Acme</title></head><body>`+
			`<div class="description"><p>Analyse the data.</p></div></body></html>`).
		route("/json", `[
			{"id": "54", "name": "Analyst", "url": "https://acme.breezy.hr/p/54-analyst",
			 "location": {"city": "Austin", "country": {"name": "United States"}, "is_remote": false},
			 "published_date": "2025-01-14T00:00:00.000Z"}
		]`)
	jobs, err := NewBreezy(fake).Fetch(context.Background(), kit.CompanyEntry{
		Company: "Acme", Provider: "breezy", Board: "acme",
	})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	read := readPostings(jobs)
	if len(read) != 1 || !strings.Contains(read[0].Description, "Analyse the data.") {
		t.Fatalf("read = %v, want 54 with the div description", read)
	}
	if m := unreadableMarkers(jobs); len(m) != 0 {
		t.Fatalf("unreadable markers = %v, want none", m)
	}
}
