package kit

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/html"

	"github.com/strelov1/freehire/internal/platform/json"
)

func TestCountryFromCode(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want []string
	}{
		{"alpha-2 lowercase", "ae", []string{"ae"}},
		{"alpha-2 uppercase", "AE", []string{"ae"}},
		{"alpha-3 as Ashby sends it", "USA", []string{"us"}},
		{"empty", "", nil},
		{"unresolved code outside the curated set", "ZZZ", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := CountryFromCode(tc.in); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("CountryFromCode(%q) = %v, want %v", tc.in, got, tc.want)
			}
		})
	}
}

// A detail request that failed tells the crawl one of two very different things, and the whole
// stale-job sweep hangs off which: 404/410 is the platform stating the posting is gone, and
// anything else is this crawl having failed to see a posting that may well still be there.
func TestDetailUnreadable(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"the platform reports the posting gone", &StatusError{Code: 404}, false},
		{"the platform reports the posting withdrawn", &StatusError{Code: 410}, false},
		{"the origin refuses this address", &StatusError{Code: 403}, true},
		{"rate limited past the client's own retries", &StatusError{Code: 429}, true},
		{"the origin is broken", &StatusError{Code: 502}, true},
		{"an unexpected status says nothing about the posting", &StatusError{Code: 401}, true},
		{"a transport failure", errors.New("dial tcp: i/o timeout"), true},
		{"a status wrapped by an adapter", fmt.Errorf("detail: %w", &StatusError{Code: 404}), false},
		{"a decode failure", fmt.Errorf("sources: decode %s: %w", "https://x/y", errors.New("EOF")), true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := DetailUnreadable(tc.err); got != tc.want {
				t.Errorf("DetailUnreadable(%v) = %v, want %v", tc.err, got, tc.want)
			}
		})
	}
}

// IsGone is DetailUnreadable's complement on a *StatusError: the same cases, read for the
// platform's answer that the page is gone.
func TestIsGone(t *testing.T) {
	for _, code := range []int{404, 410} {
		if !IsGone(&StatusError{Code: code}) || !IsGone(fmt.Errorf("detail: %w", &StatusError{Code: code})) {
			t.Errorf("IsGone(status %d) = false, want true", code)
		}
	}
	for _, err := range []error{nil, &StatusError{Code: 403}, &StatusError{Code: 500}, errors.New("dial tcp: i/o timeout")} {
		if IsGone(err) {
			t.Errorf("IsGone(%v) = true, want false", err)
		}
	}
}

func TestCollapseSpace(t *testing.T) {
	if got := CollapseSpace("  Senior \n\t Engineer  "); got != "Senior Engineer" {
		t.Errorf("CollapseSpace = %q", got)
	}
}

func TestSanitizeHTMLAndErrListingAbsent(t *testing.T) {
	if got := SanitizeHTML(`<p>Role</p><script>x()</script>`); got != "<p>Role</p>" {
		t.Errorf("SanitizeHTML = %q", got)
	}
	if err := ErrListingAbsent("greenhouse", "acme", "jobs"); err == nil || err.Error() != `greenhouse: board acme: the listing response carries no "jobs" collection` {
		t.Errorf("ErrListingAbsent = %v", err)
	}
}

type hydratePosting struct {
	id, company string
}

func hydrateBase(p hydratePosting) Job { return Job{ExternalID: p.id, Company: p.company} }

// The shared walk's contract: a stored posting and a covered one are yielded body-less, the
// budget is spent on the rest in listing order, and a page nothing answered fails the crawl
// while pages left for want of time do not.
func TestHydrateNew(t *testing.T) {
	h := Hydration{Provider: "ex", Noun: "posting", Plural: "postings", Unit: "posting pages", MaxNewPerRun: 2, Workers: 1, Deadline: time.Minute}
	postings := []hydratePosting{{"1", "Seen"}, {"2", "Covered"}, {"3", "New"}, {"4", "New"}, {"5", "Over budget"}, {"6", ""}}
	var asked []string
	gate := DetailGate{Covered: func(companies []string) map[string]bool {
		asked = companies
		return map[string]bool{"Covered": true}
	}}
	var read []string
	jobs, err := HydrateNew(context.Background(), h, postings, func(id string) bool { return id == "1" }, gate,
		nil, hydrateBase, func(p hydratePosting) any { return p.id },
		func(_ context.Context, p hydratePosting) (Job, bool, error) {
			read = append(read, p.id)
			j := hydrateBase(p)
			j.Description = "body"
			return j, true, nil
		})
	if err != nil {
		t.Fatalf("HydrateNew: %v", err)
	}
	if strings.Join(read, ",") != "3,4" {
		t.Errorf("read = %v, want only the two new postings inside the budget", read)
	}
	if want := []string{"Seen", "Covered", "New", "New", "Over budget"}; !slices.Equal(asked, want) {
		t.Errorf("gate asked about %q, want every company the listing names, in its order", asked)
	}
	if len(jobs) != 4 || !jobs[0].SeenRefresh || jobs[1].SeenRefresh || jobs[0].Description != "" || jobs[1].Description != "" || jobs[2].Description != "body" || jobs[3].Description != "body" {
		t.Fatalf("jobs = %+v, want [seen, covered, 3, 4]: seen refreshes, covered stays body-less, the two read ones carry a body", jobs)
	}
}

// A zero gate condemns nothing, and a page the detail could not read is dropped, not yielded.
func TestHydrateNewNoGate(t *testing.T) {
	h := Hydration{Provider: "ex", Noun: "posting", Plural: "postings", Unit: "posting pages", MaxNewPerRun: 10, Workers: 1, Deadline: 0}
	jobs, err := HydrateNew(context.Background(), h, []hydratePosting{{"1", ""}}, func(string) bool { return false }, DetailGate{},
		nil, hydrateBase, func(p hydratePosting) any { return p.id },
		func(context.Context, hydratePosting) (Job, bool, error) { return Job{}, false, nil })
	if err != nil || len(jobs) != 0 {
		t.Fatalf("jobs = %v, err = %v; want a page the site reported gone to be dropped quietly", jobs, err)
	}
}

// A crawl that asked for a page and got no answer is broken; one that ran out of time before
// asking is merely deferred and must not fail.
func TestHydrateNewNoneAnsweredVersusOutOfTime(t *testing.T) {
	h := Hydration{Provider: "ex", Noun: "posting", Plural: "postings", Unit: "posting pages", MaxNewPerRun: 10, Workers: 1, Deadline: 0}
	detail := func(context.Context, hydratePosting) (Job, bool, error) { return Job{}, false, errors.New("timeout") }
	_, err := HydrateNew(context.Background(), h, []hydratePosting{{"1", "New"}}, func(string) bool { return false }, DetailGate{},
		nil, hydrateBase, func(p hydratePosting) any { return p.id }, detail)
	if err == nil || err.Error() != "ex: requested 1 posting pages and none answered" {
		t.Fatalf("err = %v, want the none-answered failure with the adapter's own wording", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Hour)
	defer cancel()
	h.Deadline = 2 * time.Hour // the deadline is inside the margin from the first request
	read := false
	jobs, err := HydrateNew(ctx, h, []hydratePosting{{"1", "New"}}, func(string) bool { return false }, DetailGate{},
		nil, hydrateBase, func(p hydratePosting) any { return p.id },
		func(context.Context, hydratePosting) (Job, bool, error) { read = true; return Job{}, false, nil })
	if err != nil || read || len(jobs) != 0 {
		t.Fatalf("jobs = %v, err = %v, read = %v; want the page left for a later run, not requested and not a failure", jobs, err, read)
	}
}

// DeferIdentities keeps every listed posting the run did not read as a Deferred marker, so a
// fullCatalog source can refresh its stored row and close departed postings by source. It wins
// over MarkUnreadable, whose marker would withhold that close.
func TestHydrateNewDeferIdentitiesMarksUnreadListings(t *testing.T) {
	h := Hydration{Provider: "ex", Noun: "posting", Plural: "postings", Unit: "posting pages", MaxNewPerRun: 2, Workers: 1, DeferIdentities: true, MarkUnreadable: true}
	jobs, err := HydrateNew(context.Background(), h, []hydratePosting{{"1", "Failed"}, {"2", "Read"}, {"3", "Past budget"}},
		func(string) bool { return false }, DetailGate{}, nil, hydrateBase, func(p hydratePosting) any { return p.id },
		func(_ context.Context, p hydratePosting) (Job, bool, error) {
			if p.id == "1" {
				return Job{}, false, errors.New("timeout")
			}
			j := hydrateBase(p)
			j.Description = "body"
			return j, true, nil
		})
	if err != nil || len(jobs) != 3 {
		t.Fatalf("jobs = %+v, err = %v, want read, failed and past-budget postings", jobs, err)
	}
	if jobs[0].ExternalID != "2" {
		t.Errorf("jobs = %+v, want the posting it read before the markers", jobs)
	}
	for _, j := range jobs {
		wantDeferred := j.ExternalID != "2"
		if j.Deferred != wantDeferred || j.Unreadable != wantDeferred || (j.ExternalID == "2" && j.Description != "body") {
			t.Errorf("posting %s = %+v (deferred should be %v)", j.ExternalID, j, wantDeferred)
		}
	}
}

// The budget stops the BUFFER at MaxNewPerRun when the listing's order stands, and the walk keeps
// scanning for seen and covered postings past it; an ordered walk buffers every candidate so the
// sort can pick from all of them.
func TestHydrateNewBudgetBoundsTheBufferButNotTheScan(t *testing.T) {
	h := Hydration{Provider: "ex", Noun: "posting", Plural: "postings", Unit: "posting pages", MaxNewPerRun: 1, Workers: 1}
	var read []string
	postings := []hydratePosting{{"1", "New"}, {"2", "New"}, {"3", "Seen later"}, {"4", "Covered later"}}
	gate := DetailGate{Covered: func([]string) map[string]bool { return map[string]bool{"Covered later": true} }}
	jobs, err := HydrateNew(context.Background(), h, postings, func(id string) bool { return id == "3" }, gate, nil,
		hydrateBase, func(p hydratePosting) any { return p.id },
		func(_ context.Context, p hydratePosting) (Job, bool, error) {
			read = append(read, p.id)
			return hydrateBase(p), true, nil
		})
	if err != nil || strings.Join(read, ",") != "1" {
		t.Fatalf("read = %v, err = %v; want only the first new posting", read, err)
	}
	// Result order is the kept postings in listing order, then the read ones.
	if len(jobs) != 3 || jobs[0].ExternalID != "3" || !jobs[0].SeenRefresh || jobs[1].ExternalID != "4" || jobs[1].SeenRefresh || jobs[2].ExternalID != "1" {
		t.Fatalf("jobs = %v; want [seen 3, covered 4, read 1]: the postings past the budget are still yielded", jobs)
	}
}

// order is the adapter's say in which unseen pages the budget buys first: the listing's order
// stands without one, and the budget is taken from the head of the ordered slice.
func TestHydrateNewOrderSpendsTheBudgetOnTheHead(t *testing.T) {
	h := Hydration{Provider: "ex", Noun: "posting", Plural: "postings", Unit: "posting pages", MaxNewPerRun: 2, Workers: 1}
	var read []string
	oldest := func(unseen []hydratePosting) {
		slices.SortFunc(unseen, func(a, b hydratePosting) int { return strings.Compare(a.id, b.id) })
	}
	_, err := HydrateNew(context.Background(), h, []hydratePosting{{"3", ""}, {"1", ""}, {"2", ""}}, func(string) bool { return false }, DetailGate{}, oldest,
		hydrateBase, func(p hydratePosting) any { return p.id },
		func(_ context.Context, p hydratePosting) (Job, bool, error) {
			read = append(read, p.id)
			return hydrateBase(p), true, nil
		})
	if err != nil || strings.Join(read, ",") != "1,2" {
		t.Fatalf("read = %v, err = %v; want the two oldest after ordering, in that order", read, err)
	}
}

// Backlog spends its part of the budget on a window over the rest that moves every hour, so pages
// that stay unseen at the head cannot starve the ones behind them. A posting outside both lanes is
// deferred like any other past the budget: named once under DeferIdentities.
func TestHydrateNewBacklogWindowMovesEveryHour(t *testing.T) {
	h := Hydration{Provider: "ex", Noun: "posting", Plural: "postings", Unit: "posting pages", MaxNewPerRun: 3, Backlog: 2, Workers: 1, DeferIdentities: true}
	postings := []hydratePosting{{"1", ""}, {"2", ""}, {"3", ""}, {"4", ""}, {"5", ""}, {"6", ""}}
	run := func() (read []string) {
		t.Helper()
		jobs, err := HydrateNew(context.Background(), h, postings, func(string) bool { return false }, DetailGate{}, nil,
			hydrateBase, func(p hydratePosting) any { return p.id },
			func(_ context.Context, p hydratePosting) (Job, bool, error) {
				read = append(read, p.id)
				return hydrateBase(p), true, nil
			})
		if err != nil {
			t.Fatalf("HydrateNew: %v", err)
		}
		all := slices.Clone(read)
		for _, j := range jobs {
			if j.Deferred {
				all = append(all, j.ExternalID)
			}
		}
		if slices.Sort(all); strings.Join(all, ",") != "1,2,3,4,5,6" {
			t.Errorf("read or deferred %v, want every posting once", all)
		}
		return read
	}
	for hour, want := range []string{"1,2,3", "1,4,5", "1,6,2", "1,3,4"} {
		h.Now = time.Unix(int64(hour)*3600, 0)
		if read := run(); strings.Join(read, ",") != want {
			t.Errorf("hour %d: read %v, want %s: the head, then the window", hour, read, want)
		}
	}
	// Without Now the wall clock moves the window (the zero time would start it outside the list),
	// and a backlog above the budget takes all of it.
	h.Now = time.Time{}
	for _, backlog := range []int{2, 10} {
		h.Backlog = backlog
		if read := run(); len(read) != 3 {
			t.Errorf("backlog %d: read %v, want the budget of 3", backlog, read)
		}
	}
}

// MarkUnreadable keeps a posting whose page failed as an Unreadable marker; one the site reported
// gone is still dropped.
func TestHydrateNewMarkUnreadable(t *testing.T) {
	h := Hydration{Provider: "ex", Noun: "posting", Plural: "postings", Unit: "posting pages", MaxNewPerRun: 2, Workers: 1, MarkUnreadable: true}
	jobs, err := HydrateNew(context.Background(), h, []hydratePosting{{"1", "Failed"}, {"2", "Gone"}, {"3", "Past budget"}},
		func(string) bool { return false }, DetailGate{}, nil, hydrateBase, func(p hydratePosting) any { return p.id },
		func(_ context.Context, p hydratePosting) (Job, bool, error) {
			if p.id == "1" {
				return Job{}, false, errors.New("timeout")
			}
			return Job{}, false, nil
		})
	if want := UnreadableDetail("1", "", "Failed"); err != nil || len(jobs) != 1 || !reflect.DeepEqual(jobs[0], want) {
		t.Fatalf("jobs = %+v, err = %v; want only %+v", jobs, err, want)
	}
}

func TestPascalEmploymentType(t *testing.T) {
	cases := map[string]string{
		"FullTime": "full_time", "PartTime": "part_time",
		"Contract": "contract", "Temporary": "contract",
		"Intern": "internship", "Internship": "internship",
		"": "", "Volunteer": "",
	}
	for in, want := range cases {
		if got := PascalEmploymentType(in); got != want {
			t.Errorf("PascalEmploymentType(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSchemaEmploymentType(t *testing.T) {
	cases := map[string]string{
		"FULL_TIME": "full_time", "PART_TIME": "part_time",
		"CONTRACTOR": "contract", "TEMPORARY": "contract",
		"INTERN": "internship", "OTHER": "", "": "",
	}
	for in, want := range cases {
		if got := SchemaEmploymentType(in); got != want {
			t.Errorf("SchemaEmploymentType(%q) = %q, want %q", in, got, want)
		}
	}
	// A list stands for its first value that maps.
	for raw, want := range map[string]string{
		`"FULL_TIME"`: "full_time", `["FULL_TIME","PART_TIME"]`: "full_time", `["OTHER","PART_TIME"]`: "part_time",
		`["OTHER"]`: "", `null`: "", `42`: "",
	} {
		if got := SchemaEmploymentRaw(json.RawMessage(raw)); got != want {
			t.Errorf("SchemaEmploymentRaw(%s) = %q, want %q", raw, got, want)
		}
	}
}

func TestOneOrMany(t *testing.T) {
	type area struct {
		Name string `json:"name"`
	}
	// Both element kinds the adapters decode: an enum string, and a schema.org node. A row
	// names the kind it applies to; the other kind is a type mismatch and must error.
	tests := []struct {
		name string
		raw  string
		strs []string // want for OneOrMany[string]; nil means a type mismatch
		objs []area   // want for OneOrMany[area]; nil means a type mismatch
	}{
		{name: "one string", raw: `"FULL_TIME"`, strs: []string{"FULL_TIME"}},
		{name: "array of strings", raw: `["FULL_TIME","TEMPORARY"]`, strs: []string{"FULL_TIME", "TEMPORARY"}},
		{name: "one object", raw: `{"name":"US"}`, objs: []area{{Name: "US"}}},
		{name: "array of objects", raw: `[{"name":"US"},{"name":"Canada"}]`, objs: []area{{Name: "US"}, {Name: "Canada"}}},
		{name: "empty array", raw: `[]`, strs: []string{}, objs: []area{}},
		// null is "nothing stated" and decodes to one zero value, as it did at every caller
		// before the helper; a caller that must not keep it drops it itself (ptsecurity).
		{name: "null", raw: `null`, strs: []string{""}, objs: []area{{}}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := OneOrMany[string](json.RawMessage(tc.raw))
			if tc.strs == nil {
				if err == nil {
					t.Errorf("OneOrMany[string](%s) = %q, want a type error", tc.raw, got)
				}
			} else if err != nil || !slices.Equal(got, tc.strs) {
				t.Errorf("OneOrMany[string](%s) = %q, %v; want %q", tc.raw, got, err, tc.strs)
			}
			gotObj, err := OneOrMany[area](json.RawMessage(tc.raw))
			if tc.objs == nil {
				if err == nil {
					t.Errorf("OneOrMany[area](%s) = %+v, want a type error", tc.raw, gotObj)
				}
			} else if err != nil || !slices.Equal(gotObj, tc.objs) {
				t.Errorf("OneOrMany[area](%s) = %+v, %v; want %+v", tc.raw, gotObj, err, tc.objs)
			}
		})
	}

	// A body that is not JSON at all is an error too, never a zero value.
	for _, raw := range []string{``, `nul`, `42`} {
		if _, err := OneOrMany[string](json.RawMessage(raw)); err == nil {
			t.Errorf("OneOrMany[string](%s) must error", raw)
		}
	}
}

// A class is one whole word of the attribute, and both lookups take the first match in the page.
func TestElementLookups(t *testing.T) {
	root, err := html.Parse(strings.NewReader(
		`<div class="job-card"><p class="card">one</p><p class="card wide">two</p></div>` +
			`<script>first</script><script id="data">{"a":1}</script><script id="data">{"a":2}</script>`))
	if err != nil {
		t.Fatal(err)
	}
	for class, want := range map[string]string{"card": "one", "wide": "two", "job-card": "onetwo"} {
		if n := FirstByClass(root, class); n == nil || TextContent(n) != want {
			t.Errorf("FirstByClass(%q) = %v, want the element reading %q", class, n, want)
		}
	}
	if n := FirstByClass(root, "job"); n != nil {
		t.Errorf("FirstByClass(job) = %v, want nil: job-card is another class", n)
	}
	if got := ScriptTextByID(root, "data"); got != `{"a":1}` {
		t.Errorf("ScriptTextByID(data) = %q", got)
	}
	if got := ScriptTextByID(root, "absent"); got != "" {
		t.Errorf("ScriptTextByID(absent) = %q, want nothing", got)
	}
}
