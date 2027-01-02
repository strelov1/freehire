package sources

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/strelov1/freehire/internal/platform/json"
)

// tmtFake is a bespoke test client for the Job Market Finland adapter. The search URL is constant
// (region and page live in the POST body), so it decodes the body to serve the right region's
// page, and it serves details by the id in the GET URL. Unset ids return a not-found error,
// exercising the detail-fallback path.
type tmtFake struct {
	// regions maps a region code to its postings. A region left out answers with those of the
	// lowest code, which the shard-dedup collapses: the portal has no region without postings.
	regions map[string][]tmtListItem
	// total overrides the catalogue's stated size, by default the distinct postings of regions, and
	// regionTotal a region's, by default its postings; a negative one leaves it out.
	total       int
	regionTotal int
	// repeatPage answers that page of a region with the postings of the one before it.
	repeatPage int
	// failRegion fails a region's search.
	failRegion string
	// details maps a posting id to its detail JSON; a missing id fails the GET.
	details map[string]string
	// forbidden ids answer the detail GET with a 403 (the portal's rate-limit response).
	forbidden map[string]bool
}

func (f *tmtFake) PostJSON(_ context.Context, _ string, body, v any) error {
	raw, _ := json.Marshal(body)
	var req tmtSearchBody
	if err := json.Unmarshal(raw, &req); err != nil {
		return err
	}
	var resp tmtSearchResponse
	if len(req.Filters.Regions) == 0 {
		distinct := map[string]bool{}
		for _, items := range f.regions {
			for _, it := range items {
				distinct[it.ID] = true
			}
		}
		resp.TotalElements = len(distinct)
		if f.total != 0 {
			resp.TotalElements = max(f.total, 0)
		}
	} else {
		region, page := req.Filters.Regions[0], req.Paging.PageNumber
		if region == f.failRegion {
			return errors.New("tmtFake: search boom")
		}
		items, ok := f.regions[region]
		if !ok && len(f.regions) > 0 {
			items = f.regions[slices.Min(slices.Collect(maps.Keys(f.regions)))]
		}
		resp.TotalElements = len(items)
		if f.regionTotal != 0 {
			resp.TotalElements = max(f.regionTotal, 0)
		}
		resp.LastPage = (len(items) + tmtPageSize - 1) / tmtPageSize
		if f.repeatPage > 0 && page == f.repeatPage {
			page--
		}
		if from := page * tmtPageSize; from < len(items) {
			resp.Content = items[from:min(from+tmtPageSize, len(items))]
		}
	}
	out, _ := json.Marshal(resp)
	return json.Unmarshal(out, v)
}

func (f *tmtFake) GetJSON(_ context.Context, url string, v any) error {
	id := url[strings.LastIndex(url, "/")+1:]
	if f.forbidden[id] {
		return &StatusError{Method: "GET", Code: 403, URL: url}
	}
	body, ok := f.details[id]
	if !ok {
		return fmt.Errorf("tmtFake: no detail for %s", id)
	}
	return json.Unmarshal([]byte(body), v)
}

func listItem(id, region, titleFI, company string) tmtListItem {
	it := tmtListItem{ID: id, PublishDate: "2026-07-15T17:55:01.597Z"}
	it.Title = tmtLang{"fi": titleFI}
	it.Employer.OwnerName = tmtLang{"fi": company}
	it.Location.Municipalities = []struct {
		Label tmtLang `json:"label"`
	}{{Label: tmtLang{"fi": "Helsinki", "en": "Helsinki"}}}
	_ = region
	return it
}

func detailJSON(titleEN, company, contentType, body string) string {
	return fmt.Sprintf(`{
		"descriptionsContentType": %q,
		"position": {"title": {"en": %q}, "jobDescription": {"en": %q}},
		"owner": {"company": {"en": %q}},
		"application": {"published": "2026-07-10T09:00:00Z"}
	}`, contentType, titleEN, body, company)
}

func TestTyomarkkinatoriLangPick(t *testing.T) {
	if got := (tmtLang{"fi": "Kokki", "en": "Cook"}).pick(); got != "Cook" {
		t.Errorf("pick() = %q, want English preferred", got)
	}
	if got := (tmtLang{"sv": "Kock", "fi": "Kokki"}).pick(); got != "Kokki" {
		t.Errorf("pick() = %q, want Finnish over Swedish", got)
	}
	if got := (tmtLang{}).pick(); got != "" {
		t.Errorf("pick() = %q, want empty", got)
	}
	if got := (tmtLang{"fi": "x"}).lang(); got != "fi" {
		t.Errorf("lang() = %q, want fi", got)
	}
	if got := (tmtLang{"en": "x", "fi": "y"}).lang(); got != "en" {
		t.Errorf("lang() = %q, want en", got)
	}
}

// TestTyomarkkinatoriFetchShardsAndMaps verifies the region-shard crawl: a posting returned by two
// region shards is kept once, and its fields come from the list plus the detail (detail title,
// employer, and published date win).
func TestTyomarkkinatoriFetchShardsAndMaps(t *testing.T) {
	shared := listItem("a1", "01", "Ohjelmistokehittäjä", "Bambu Food Oy")
	fake := &tmtFake{
		regions: map[string][]tmtListItem{
			"01": {shared, listItem("a2", "01", "Kokki", "Ravintola Oy")},
			"06": {shared}, // same posting surfaces in a second region — must dedup
		},
		details: map[string]string{
			"a1": detailJSON("Software Developer", "Hyperion Robotics", "plain", "Build things."),
			"a2": detailJSON("Cook", "Ravintola Oy", "plain", "Cook things."),
		},
	}

	jobs, err := NewTyomarkkinatori(fake).Fetch(context.Background(), CompanyEntry{})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if len(jobs) != 2 {
		t.Fatalf("got %d jobs, want 2 (deduped across shards)", len(jobs))
	}
	a1, ok := jobByID(jobs, "a1")
	if !ok {
		t.Fatal("posting a1 missing")
	}
	if a1.Title != "Software Developer" {
		t.Errorf("Title = %q, want detail title", a1.Title)
	}
	if a1.Company != "Hyperion Robotics" {
		t.Errorf("Company = %q, want detail owner.company", a1.Company)
	}
	if a1.URL != "https://tyomarkkinatori.fi/henkiloasiakkaat/avoimet-tyopaikat/a1/fi" {
		t.Errorf("URL = %q", a1.URL)
	}
	if a1.Location != "Helsinki, Finland" {
		t.Errorf("Location = %q, want municipality + Finland", a1.Location)
	}
	if a1.PostedAt == nil || !a1.PostedAt.Equal(time.Date(2026, 7, 10, 9, 0, 0, 0, time.UTC)) {
		t.Errorf("PostedAt = %v, want detail published 2026-07-10T09:00:00Z", a1.PostedAt)
	}
}

// The source is swept by source, so a listing missing a region, or a page of one, must fail rather
// than read as a smaller catalogue.
func TestTyomarkkinatoriFailsOnAnIncompleteListing(t *testing.T) {
	var many []tmtListItem
	for i := range 2*tmtPageSize + 20 {
		many = append(many, listItem(fmt.Sprintf("a%d", i), "01", "Kokki", "Ravintola Oy"))
	}
	regions := map[string][]tmtListItem{"01": many, "06": {listItem("b1", "06", "Kokki", "Ravintola Oy")}}
	all := func(string) bool { return true }
	fetch := func(f *tmtFake) (int, error) {
		jobs, err := NewTyomarkkinatori(f).(HydratingSource).FetchNew(context.Background(), CompanyEntry{}, all)
		return len(jobs), err
	}

	if n, err := fetch(&tmtFake{regions: regions}); err != nil || n != len(many)+1 {
		t.Fatalf("whole listing: %d postings, err %v; want %d and no error", n, err, len(many)+1)
	}
	for name, f := range map[string]*tmtFake{
		"a later region fails":               {regions: regions, failRegion: "06"},
		"a region answers with nothing":      {regions: map[string][]tmtListItem{"01": many, "06": {}}},
		"the shards fall short of the total": {regions: regions, total: 2 * len(many)},
		"the portal states no total":         {regions: regions, total: -1},
		"nothing is listed":                  {},
	} {
		if _, err := fetch(f); err == nil {
			t.Errorf("%s: FetchNew succeeded, want an error", name)
		}
	}
	// A page repeated in place of another hides its postings. In a large region they are under the
	// tolerance, except for the last page, which the listing may leave with nothing new as it moves.
	var large []tmtListItem
	for i := range 30*tmtPageSize + 1 {
		large = append(large, listItem(fmt.Sprintf("c%d", i), "01", "Kokki", "Ravintola Oy"))
	}
	for _, c := range []struct {
		items  []tmtListItem
		repeat int
		whole  bool
	}{{many, 1, false}, {large, 7, false}, {large, 30, true}} {
		src := tyomarkkinatori{http: &tmtFake{regions: map[string][]tmtListItem{"01": c.items}, repeatPage: c.repeat}}
		if _, err := src.listRegion(context.Background(), "01"); (err == nil) != c.whole {
			t.Errorf("page %d of %d postings repeated: err %v, want it to pass: %v", c.repeat, len(c.items), err, c.whole)
		}
	}
	// What a small region loses fits the tolerance of the whole, so each region answers for its own.
	small := map[string][]tmtListItem{"21": many[:20]}
	for stated, whole := range map[int]bool{20: true, 21: true, 22: false, 100: false, -1: false} {
		src := tyomarkkinatori{http: &tmtFake{regions: small, regionTotal: stated}}
		if _, err := src.listRegion(context.Background(), "21"); (err == nil) != whole {
			t.Errorf("a region naming 20 postings and stating %d: err %v, want it to pass: %v", stated, err, whole)
		}
	}
}

// A listed posting that stopped naming its employer cannot be stored, but the row stored before is
// still open, so it must not read as unlisted.
func TestTyomarkkinatoriDefersAPostingWithoutAnEmployer(t *testing.T) {
	fake := &tmtFake{regions: map[string][]tmtListItem{"01": {listItem("a1", "01", "Kokki", "")}}}
	all := func(string) bool { return true }
	jobs, err := NewTyomarkkinatori(fake).(HydratingSource).FetchNew(context.Background(), CompanyEntry{}, all)
	if err != nil || len(jobs) != 1 || !jobs[0].Deferred || jobs[0].ExternalID != "a1" {
		t.Fatalf("got %+v, err %v; want the posting deferred by its identity", jobs, err)
	}
}

// TestTyomarkkinatoriFetchNewHydratesOnlyNew verifies the HydratingSource contract: a seen posting
// is refreshed (SeenRefresh, no detail request, empty description), an unseen one is hydrated.
func TestTyomarkkinatoriFetchNewHydratesOnlyNew(t *testing.T) {
	fake := &tmtFake{
		regions: map[string][]tmtListItem{
			"01": {listItem("old", "01", "Vanha", "Acme Oy"), listItem("new", "01", "Uusi", "Beta Oy")},
		},
		details: map[string]string{
			// Only "new" has a detail; "old" must never be fetched (it is seen).
			"new": detailJSON("New Role", "Beta Oy", "plain", "Fresh body."),
		},
	}
	seen := func(id string) bool { return id == "old" }

	jobs, err := NewTyomarkkinatori(fake).(HydratingSource).FetchNew(context.Background(), CompanyEntry{}, seen)
	if err != nil {
		t.Fatalf("FetchNew: %v", err)
	}
	old, oldOK := jobByID(jobs, "old")
	nu, nuOK := jobByID(jobs, "new")
	if !oldOK || !old.SeenRefresh {
		t.Errorf("seen posting should be SeenRefresh, got %+v (ok=%v)", old, oldOK)
	}
	if !nuOK || nu.SeenRefresh {
		t.Errorf("unseen posting should be hydrated, got %+v (ok=%v)", nu, nuOK)
	}
	if nuOK && nu.Title != "New Role" {
		t.Errorf("unseen Title = %q, want hydrated detail title", nu.Title)
	}
}

// TestTyomarkkinatoriRateLimitedDetailDeferred verifies the 403 latch: the portal rate-limits the
// detail endpoint under a cold-start crawl, so a 403'd unseen posting is DEFERRED by its identity (a
// later run hydrates it with a real description) rather than ingested description-less. A plain drop
// would let the source's close retire a stored posting that reads as unseen while the portal lists
// it. A seen posting is still refreshed. Contrast with a non-403 detail failure, which falls back to
// list-only so the posting is not lost.
func TestTyomarkkinatoriRateLimitedDetailDeferred(t *testing.T) {
	fake := &tmtFake{
		regions: map[string][]tmtListItem{
			"01": {
				listItem("seen1", "01", "Vanha", "Acme Oy"),
				listItem("rl1", "01", "Kehittäjä", "Beta Oy"),
				listItem("rl2", "01", "Suunnittelija", "Gamma Oy"),
			},
		},
		forbidden: map[string]bool{"rl1": true, "rl2": true},
	}
	seen := func(id string) bool { return id == "seen1" }

	jobs, err := NewTyomarkkinatori(fake).(HydratingSource).FetchNew(context.Background(), CompanyEntry{}, seen)
	if err != nil {
		t.Fatalf("FetchNew: %v", err)
	}
	for id, company := range map[string]string{"rl1": "Beta Oy", "rl2": "Gamma Oy"} {
		if j, ok := jobByID(jobs, id); !ok || !j.Deferred || j.Company != company {
			t.Errorf("rate-limited posting %s = %+v, want it deferred by its identity", id, j)
		}
	}
	// The seen posting is still refreshed (no detail request).
	if s, ok := jobByID(jobs, "seen1"); !ok || !s.SeenRefresh {
		t.Errorf("seen posting should still be SeenRefresh, got %+v (ok=%v)", s, ok)
	}
}

// TestTyomarkkinatoriDetailFailureFallsBackToListOnly verifies a NON-403 detail failure (e.g. a
// 404 or transient error) still ingests the posting list-only, so a genuinely broken detail does
// not lose an otherwise-complete posting.
func TestTyomarkkinatoriDetailFailureFallsBackToListOnly(t *testing.T) {
	fake := &tmtFake{
		regions: map[string][]tmtListItem{
			// "broken" has no detail entry → generic (non-403) GET failure.
			"01": {listItem("broken", "01", "Rikki", "Acme Oy")},
		},
	}
	jobs, err := NewTyomarkkinatori(fake).Fetch(context.Background(), CompanyEntry{})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	j, ok := jobByID(jobs, "broken")
	if !ok {
		t.Fatal("posting with a failed (non-403) detail should be ingested list-only")
	}
	if j.SeenRefresh {
		t.Error("list-only fallback must not be a SeenRefresh")
	}
	if j.Description != "" {
		t.Errorf("list-only job should have no description, got %q", j.Description)
	}
}

// TestTMTDescription pins the contract for the description renderer (the learning contribution).
//
// The body is stored as sanitized HTML. It arrives in two shapes, flagged by contentType:
//   - "markdown": CommonMark — render it (markdownToHTML) so "**bold**" etc. become real tags.
//   - "plain": literal text whose SINGLE newlines are meaningful (postings lay out
//     "Location: …\nWork mode: …\n" line by line). Feeding plain text straight through a
//     CommonMark renderer collapses those single newlines into spaces (soft breaks) and merges the
//     lines — the trade-off to resolve. Preserve the line structure in the rendered HTML.
//
// An empty body renders to "". The output is always sanitized HTML.
func TestTMTDescription(t *testing.T) {
	// Empty stays empty regardless of content type.
	if got := tmtDescription("plain", "  "); got != "" {
		t.Errorf("tmtDescription(plain, blank) = %q, want empty", got)
	}

	// Markdown is rendered: bold becomes a tag, not literal asterisks.
	md := tmtDescription("markdown", "We need a **developer**.")
	if strings.Contains(md, "**") {
		t.Errorf("markdown not rendered: %q", md)
	}
	if !strings.Contains(md, "developer") {
		t.Errorf("markdown lost content: %q", md)
	}

	// Plain text keeps its two lines distinct — they must not be merged into one run of text.
	plain := tmtDescription("plain", "Location: Espoo\nWork mode: Hybrid")
	if !strings.Contains(plain, "Location: Espoo") || !strings.Contains(plain, "Work mode: Hybrid") {
		t.Errorf("plain lost content: %q", plain)
	}
	if strings.Contains(plain, "Location: Espoo Work mode: Hybrid") {
		t.Errorf("plain merged its two lines into one: %q", plain)
	}
}
