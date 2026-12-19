package ats

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/strelov1/freehire/internal/ingest/sources/kit"
	"golang.org/x/net/html"
)

func TestAshbyProvider(t *testing.T) {
	if got := NewAshby(nil).Provider(); got != "ashby" {
		t.Errorf("Provider() = %q, want %q", got, "ashby")
	}
}

// Ashby earns fullBoardListing because the listing uses one unpaginated request that returns the
// board's whole jobs array in one response — there is no loop that could stop early, so any
// listing failure aborts the whole Fetch rather than returning a partial result.
func TestAshbyMarkers(t *testing.T) {
	s := NewAshby(nil)
	if _, ok := s.(interface{ FullBoardListing() }); !ok {
		t.Error("ashby should implement the fullBoardListing marker")
	}
}

// A listing fetch failure must abort the whole Fetch, never return a partial result as
// success — the property TestAshbyMarkers' fullBoardListing claim rests on.
func TestAshbyFetchPropagatesAListingError(t *testing.T) {
	fake := &fakeHTTP{err: errors.New("boom")}
	if _, err := NewAshby(fake).Fetch(context.Background(), kit.CompanyEntry{Board: "acme"}); err == nil {
		t.Fatal("Fetch succeeded despite a listing error")
	}
}

func TestAshbyFetch(t *testing.T) {
	fake := &fakeHTTP{body: `{
		"jobs": [
			{
				"id": "job-uuid",
				"title": "Platform Engineer",
				"location": "San Francisco",
				"jobUrl": "https://jobs.ashbyhq.com/ashby/job-uuid",
				"publishedAt": "2024-01-15T10:00:00.000Z",
				"descriptionPlain": "Run the platform.",
				"descriptionHtml": "<p>Run the <strong>platform</strong>.</p><script>x()</script>",
				"isRemote": true
			}
		]
	}`}

	jobs, err := NewAshby(fake).Fetch(context.Background(), kit.CompanyEntry{
		Company: "Ashby", Provider: "ashby", Board: "ashby",
	})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}

	if !strings.Contains(fake.gotURL, "ashby") {
		t.Errorf("requested URL %q should target the board", fake.gotURL)
	}
	if len(jobs) != 1 {
		t.Fatalf("len(jobs) = %d, want 1", len(jobs))
	}

	j := jobs[0]
	if j.ExternalID != "job-uuid" {
		t.Errorf("ExternalID = %q, want %q", j.ExternalID, "job-uuid")
	}
	if j.Title != "Platform Engineer" {
		t.Errorf("Title = %q", j.Title)
	}
	if j.URL != "https://jobs.ashbyhq.com/ashby/job-uuid" {
		t.Errorf("URL = %q", j.URL)
	}
	if j.Company != "Ashby" {
		t.Errorf("Company = %q, want the configured company", j.Company)
	}
	if j.Location != "San Francisco" {
		t.Errorf("Location = %q", j.Location)
	}
	if !strings.Contains(j.Description, "<strong>platform</strong>") {
		t.Errorf("Description should be the sanitized descriptionHtml, got %q", j.Description)
	}
	if strings.Contains(j.Description, "<script") {
		t.Errorf("Description retained a script tag, got %q", j.Description)
	}
	// This posting carries no workplaceType, so isRemote is the fallback that resolves
	// the mode — and Remote follows from that resolved mode (see MapAshbyPosting).
	if !j.Remote {
		t.Error("Remote = false, want true from the kit.IsRemote fallback")
	}
	if j.WorkMode != "remote" {
		t.Errorf("WorkMode = %q, want remote from the kit.IsRemote fallback", j.WorkMode)
	}
	if j.PostedAt == nil {
		t.Error("PostedAt = nil, want parsed publishedAt with milliseconds")
	}
}

// Ashby sets isRemote on every posting that is not strictly onsite, so a hybrid role
// carries isRemote=true alongside workplaceType="Hybrid". workplaceType is the field the
// Ashby board itself renders as "Location Type", so it decides the work mode.
func TestAshbyFetchWorkplaceTypeBeatsIsRemote(t *testing.T) {
	fake := &fakeHTTP{body: `{
		"jobs": [
			{
				"id": "hybrid-uuid",
				"title": "Senior Web Designer",
				"location": "Vilnius",
				"jobUrl": "https://jobs.ashbyhq.com/surfshark/hybrid-uuid",
				"publishedAt": "2026-07-28T09:35:42.943+00:00",
				"descriptionHtml": "<p>Design it.</p>",
				"isRemote": true,
				"workplaceType": "Hybrid"
			}
		]
	}`}

	jobs, err := NewAshby(fake).Fetch(context.Background(), kit.CompanyEntry{
		Company: "Surfshark", Provider: "ashby", Board: "surfshark",
	})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if len(jobs) != 1 {
		t.Fatalf("len(jobs) = %d, want 1", len(jobs))
	}

	j := jobs[0]
	if j.WorkMode != "hybrid" {
		t.Errorf("WorkMode = %q, want hybrid from workplaceType", j.WorkMode)
	}
	// A hybrid role requires office presence, so it is not remote — and its location
	// text carries no "remote" to trigger the heuristic either.
	if j.Remote {
		t.Error("Remote = true, want false: a hybrid role is not remote")
	}
}

// Ashby states the country as an alpha-3 code under address.postalAddress.addressCountry
// — a structured field the location string ("New York, NY (HQ)") does not spell out.
func TestAshbyFetchDecodesStructuredCountry(t *testing.T) {
	fake := &fakeHTTP{body: `{
		"jobs": [
			{
				"id": "ny-uuid",
				"title": "Backend Engineer",
				"location": "New York, NY (HQ)",
				"jobUrl": "https://jobs.ashbyhq.com/ramp/ny-uuid",
				"address": {"postalAddress": {"addressRegion": "NY", "addressCountry": "USA"}}
			}
		]
	}`}

	jobs, err := NewAshby(fake).Fetch(context.Background(), kit.CompanyEntry{
		Company: "Ramp", Provider: "ashby", Board: "ramp",
	})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if len(jobs) != 1 {
		t.Fatalf("len(jobs) = %d, want 1", len(jobs))
	}
	if got, want := jobs[0].Countries, []string{"us"}; !reflect.DeepEqual(got, want) {
		t.Errorf("Countries = %v, want %v (normalized from the alpha-3 addressCountry)", got, want)
	}
}

// A posting whose address carries no addressCountry (most non-US boards) leaves
// Countries nil rather than guessing from the free-text location.
func TestAshbyFetchNoAddressLeavesCountriesEmpty(t *testing.T) {
	fake := &fakeHTTP{body: `{
		"jobs": [
			{"id": "no-addr", "title": "Support Engineer", "location": "Remote"}
		]
	}`}

	jobs, err := NewAshby(fake).Fetch(context.Background(), kit.CompanyEntry{
		Company: "Acme", Provider: "ashby", Board: "acme",
	})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if got := jobs[0].Countries; got != nil {
		t.Errorf("Countries = %v, want nil", got)
	}
}

func TestAshbyFetchRequestsCompensation(t *testing.T) {
	fake := &fakeHTTP{body: `{"jobs": []}`}
	if _, err := NewAshby(fake).Fetch(context.Background(), kit.CompanyEntry{Company: "Acme", Provider: "ashby", Board: "acme"}); err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if !strings.Contains(fake.gotURL, "includeCompensation=true") {
		t.Errorf("requested URL %q should include includeCompensation=true — omitted, the API drops the field entirely", fake.gotURL)
	}
}

// Live-verified (2026-08-14): a real OpenAI posting carries exactly this shape — a
// Salary component alongside an EquityCashValue one, which must be ignored.
func TestAshbyFetchReadsSalaryComponent(t *testing.T) {
	fake := &fakeHTTP{body: `{
		"jobs": [{
			"id": "1", "title": "Research Engineer",
			"compensation": {
				"compensationTiers": [{
					"components": [
						{"compensationType": "Salary", "interval": "1 YEAR", "currencyCode": "USD", "minValue": 257000, "maxValue": 335000},
						{"compensationType": "EquityCashValue", "interval": "1 YEAR", "currencyCode": "USD", "minValue": null, "maxValue": null}
					]
				}]
			}
		}]
	}`}
	jobs, err := NewAshby(fake).Fetch(context.Background(), kit.CompanyEntry{Company: "OpenAI", Provider: "ashby", Board: "openai"})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	j := jobs[0]
	if j.SalaryMin == nil || *j.SalaryMin != 257000 {
		t.Errorf("SalaryMin = %v, want 257000", j.SalaryMin)
	}
	if j.SalaryMax == nil || *j.SalaryMax != 335000 {
		t.Errorf("SalaryMax = %v, want 335000", j.SalaryMax)
	}
	if j.SalaryCurrency != "USD" || j.SalaryPeriod != "year" {
		t.Errorf("SalaryCurrency/SalaryPeriod = %q/%q, want USD/year", j.SalaryCurrency, j.SalaryPeriod)
	}
}

func TestAshbyFetchIgnoresNonSalaryComponents(t *testing.T) {
	fake := &fakeHTTP{body: `{
		"jobs": [{
			"id": "1", "title": "Sales Rep",
			"compensation": {
				"compensationTiers": [{
					"components": [
						{"compensationType": "Commission", "interval": "1 YEAR", "currencyCode": "USD", "minValue": null, "maxValue": null},
						{"compensationType": "Bonus", "interval": "1 YEAR", "currencyCode": "USD", "minValue": null, "maxValue": null}
					]
				}]
			}
		}]
	}`}
	jobs, err := NewAshby(fake).Fetch(context.Background(), kit.CompanyEntry{Company: "Acme", Provider: "ashby", Board: "acme"})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if j := jobs[0]; j.SalaryMin != nil || j.SalaryMax != nil {
		t.Errorf("SalaryMin/Max = %v/%v, want both nil (no Salary-typed component present)", j.SalaryMin, j.SalaryMax)
	}
}

type ashbyTestHTTP struct {
	listing fakeHTTP
	roots   []string
	rootErr error
	cancel  context.CancelFunc
}

func (f *ashbyTestHTTP) GetJSON(ctx context.Context, url string, v any) error {
	return f.listing.GetJSON(ctx, url, v)
}

func (f *ashbyTestHTTP) GetHTML(_ context.Context, url string) (*html.Node, error) {
	f.roots = append(f.roots, url)
	if f.cancel != nil {
		f.cancel()
	}
	return nil, f.rootErr
}

const ashbyHostedListing = `{"jobs":[
	{"id":"one","jobUrl":"https://jobs.ashbyhq.com/acme/one",
	 "compensation":{"compensationTiers":[{"components":[
		{"compensationType":"Salary","interval":"1 YEAR","currencyCode":"USD","minValue":100000,"maxValue":120000}
	 ]}]}},
	{"id":"two","jobUrl":"https://jobs.ashbyhq.com/acme/two"},
	{"id":"three","jobUrl":"https://jobs.ashbyhq.com/acme/three"}
]}`

func TestAshbyHostedSiteDisappearanceAndRecovery(t *testing.T) {
	const root = "https://jobs.ashbyhq.com/acme"
	fake := &ashbyTestHTTP{
		listing: fakeHTTP{body: ashbyHostedListing},
		rootErr: fmt.Errorf("get root: %w", &kit.StatusError{Code: 404}),
	}
	source := NewAshby(fake)
	entry := kit.CompanyEntry{Board: "acme", Company: "Acme"}
	jobs, err := source.Fetch(context.Background(), entry)
	if len(jobs) != 0 || !errors.Is(err, kit.ErrBoardGone) {
		t.Fatalf("disabled site returned %d jobs, err = %v", len(jobs), err)
	}
	if !strings.Contains(err.Error(), "acme") || !strings.Contains(err.Error(), "hosted site returned 404") {
		t.Errorf("missing hosted site diagnostic: %v", err)
	}
	if fake.listing.gotURL != ashbyBaseURL+"/acme?includeCompensation=true" || !reflect.DeepEqual(fake.roots, []string{root}) {
		t.Fatalf("listing = %q, roots = %v", fake.listing.gotURL, fake.roots)
	}

	fake.rootErr = nil
	jobs, err = source.Fetch(context.Background(), entry)
	if err != nil || len(jobs) != 3 || !reflect.DeepEqual(fake.roots, []string{root, root}) {
		t.Fatalf("recovery returned %d jobs, err = %v, roots = %v", len(jobs), err, fake.roots)
	}
	for i, id := range []string{"one", "two", "three"} {
		if j := jobs[i]; j.ExternalID != id || j.URL != root+"/"+id || j.Company != entry.Company {
			t.Errorf("job %d: ID = %q, URL = %q, company = %q", i, j.ExternalID, j.URL, j.Company)
		}
	}
	j := jobs[0]
	if j.SalaryMin == nil || *j.SalaryMin != 100000 || j.SalaryMax == nil || *j.SalaryMax != 120000 || j.SalaryCurrency != "USD" || j.SalaryPeriod != "year" {
		t.Errorf("unexpected compensation after recovery: %+v", j)
	}
}

func TestAshbyHostedBoardSlug(t *testing.T) {
	for _, tc := range []struct{ board, jobSlug, rootSlug string }{
		{"abridge", "Abridge", "abridge"},
		{"stony%20creek%20homes", "Stony%20Creek%20Homes", "stony%20creek%20homes"},
		{"stony creek homes", "stony%20creek%20homes", "stony%20creek%20homes"},
		{"100%", "100%25", "100%25"},
	} {
		t.Run(tc.board, func(t *testing.T) {
			body := strings.ReplaceAll(ashbyHostedListing, "/acme/", "/"+tc.jobSlug+"/")
			fake := &ashbyTestHTTP{listing: fakeHTTP{body: body}}
			if _, err := NewAshby(fake).Fetch(context.Background(), kit.CompanyEntry{Board: tc.board}); err != nil {
				t.Fatal(err)
			}
			want := []string{"https://jobs.ashbyhq.com/" + tc.rootSlug}
			if !reflect.DeepEqual(fake.roots, want) {
				t.Errorf("hosted requests = %q, want %q", fake.roots, want)
			}
		})
	}
}

func TestAshbyJSONOnlyReplay(t *testing.T) {
	client := struct{ kit.JSONGetter }{&fakeHTTP{body: ashbyHostedListing}}
	jobs, err := NewAshby(client).Fetch(context.Background(), kit.CompanyEntry{Board: "acme"})
	if err != nil || len(jobs) != 3 {
		t.Fatalf("JSON replay returned %d jobs, err = %v", len(jobs), err)
	}
}

func TestAshbyInconclusiveHostedSite(t *testing.T) {
	for _, probeErr := range []error{
		context.DeadlineExceeded,
		&kit.StatusError{Code: 404, Challenge: true},
		&kit.StatusError{Code: 403},
		&kit.StatusError{Code: 429},
		&kit.StatusError{Code: 503},
	} {
		fake := &ashbyTestHTTP{listing: fakeHTTP{body: ashbyHostedListing}, rootErr: probeErr}
		jobs, err := NewAshby(fake).Fetch(context.Background(), kit.CompanyEntry{Board: "acme"})
		if err != nil || len(jobs) != 3 || len(fake.roots) != 1 {
			t.Errorf("probe %v: got %d jobs, err = %v, roots = %v", probeErr, len(jobs), err, fake.roots)
		}
	}
}

func TestAshbyHostedSiteCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	fake := &ashbyTestHTTP{listing: fakeHTTP{body: ashbyHostedListing}, cancel: cancel, rootErr: context.Canceled}
	jobs, err := NewAshby(fake).Fetch(ctx, kit.CompanyEntry{Board: "acme"})
	if err != nil || len(jobs) != 3 || len(fake.roots) != 1 {
		t.Fatalf("canceled probe returned %d jobs, err = %v, roots = %v", len(jobs), err, fake.roots)
	}
}

func TestAshbySkipsHostedSite(t *testing.T) {
	for _, tc := range []struct {
		name     string
		body     string
		apiErr   error
		wantJobs int
		wantErr  bool
	}{
		{"empty", `{"jobs":[]}`, nil, 0, false},
		{"missing", `{}`, nil, 0, true},
		{"null", `{"jobs":null}`, nil, 0, true},
		{"API failure", "", &kit.StatusError{Code: 404}, 0, true},
		{"custom", `{"jobs":[{"jobUrl":"https://careers.example.com/acme/one"}]}`, nil, 1, false},
		{"mixed", strings.Replace(ashbyHostedListing, "jobs.ashbyhq.com/acme/three", "careers.example.com/three", 1), nil, 3, false},
		{"other board", strings.Replace(ashbyHostedListing, "/acme/", "/acme2/", 1), nil, 3, false},
		{"missing URL", `{"jobs":[{}]}`, nil, 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := &ashbyTestHTTP{listing: fakeHTTP{body: tc.body, err: tc.apiErr}}
			jobs, err := NewAshby(fake).Fetch(context.Background(), kit.CompanyEntry{Board: "acme"})
			if len(fake.roots) != 0 || len(jobs) != tc.wantJobs || (err != nil) != tc.wantErr || errors.Is(err, kit.ErrBoardGone) {
				t.Fatalf("got %d jobs, err = %v, roots = %v", len(jobs), err, fake.roots)
			}
			if tc.apiErr != nil && !errors.Is(err, tc.apiErr) {
				t.Errorf("lost API error: %v", err)
			}
		})
	}
}
