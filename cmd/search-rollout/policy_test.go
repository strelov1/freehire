package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/strelov1/freehire/internal/search/rollout"
	"github.com/strelov1/freehire/internal/search/search"
)

func upgrade(phase string) rollout.State {
	return rollout.State{Writer: "a", Candidate: "b", Epoch: 2, Phase: phase}
}

// write classifies a request as the gateway does before deciding on it.
func write(t *testing.T, method, path, query, contentType, body string) (operation, error) {
	t.Helper()
	op, err := classify(method, path, query, []byte(body))
	if err != nil {
		return op, err
	}
	return op, affected(&op, contentType, []byte(body))
}

func TestWritesReadTheirJobs(t *testing.T) {
	for _, c := range []struct {
		method, path, query, contentType, body, kind string
		ids                                          []int64
	}{
		{"POST", "/indexes/jobs/documents", "", "application/json", `[{"id":1},{"id":2}]`, "replace", []int64{1, 2}},
		{"PUT", "/indexes/jobs/documents", "", "application/x-ndjson", "{\"id\":3}\n{\"id\":4}\n", "merge", []int64{3, 4}},
		{"POST", "/indexes/jobs/documents", "skipCreation=true", "application/json", `[{"id":5}]`, "patch", []int64{5}},
		{"POST", "/indexes/jobs/documents/delete-batch", "", "application/json", `[6,"7"]`, "delete", []int64{6, 7}},
		{"POST", "/indexes/jobs/documents/edit", "", "application/json", `{"filter":"(id IN [8, 9]) AND NOT is_closed = true"}`, "edit", []int64{8, 9}},
		{"POST", "/swap-indexes", "", "application/json", `[{"indexes":["jobs","jobs_rebuild"]}]`, "swap", nil},
		{"POST", "/indexes/jobs_rebuild/publish", "", "application/json", `{}`, "publish", nil},
		{"PUT", "/indexes/jobs/drain-position", "", "application/json", `{}`, "position", nil},
		{"PUT", "/indexes/jobs_rebuild/drain-position", "", "application/json", `{}`, "position", nil},
	} {
		op, err := write(t, c.method, c.path, c.query, c.contentType, c.body)
		if err != nil || op.kind != c.kind || !slices.Equal(op.ids, c.ids) {
			t.Errorf("%s %s %s: got %+v, %v", c.method, c.path, c.body, op, err)
		}
		want := 10 * time.Minute
		if c.kind == "swap" || c.kind == "publish" {
			want = 2 * time.Hour
		}
		if got := op.timeout(); got != want {
			t.Errorf("%s timeout = %s, want %s", c.kind, got, want)
		}
	}
}

// The freshness expiry is recognised by its text, so the test sends the one the
// Go client writes.
func TestTheClientExpiryNeedsNoReplay(t *testing.T) {
	var edit []byte
	engine := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/indexes/jobs/search":
			_, _ = io.WriteString(w, `{"hits":[],"estimatedTotalHits":1,"totalHits":1}`)
		case "/indexes/jobs/documents/edit":
			edit, _ = io.ReadAll(r.Body)
			w.WriteHeader(http.StatusAccepted)
			_, _ = io.WriteString(w, `{"taskUid":1,"indexUid":"jobs","status":"enqueued"}`)
		default:
			_, _ = io.WriteString(w, `{"uid":1,"indexUid":"jobs","status":"succeeded"}`)
		}
	}))
	defer engine.Close()
	if _, err := search.NewClient(engine.URL, "key").ExpireFresh(t.Context(), time.Now()); err != nil {
		t.Fatal(err)
	}
	op, err := classify("POST", "/indexes/jobs/documents/edit", "", edit)
	if err != nil || op.kind != "edit" {
		t.Fatalf("expiry %s: %+v, %v", edit, op, err)
	}
	// Both routes choose their deadline before the writer alone calls affected.
	if got := op.timeout(); got != 2*time.Hour {
		t.Errorf("freshness expiry timeout = %s, want 2h", got)
	}
	if err := affected(&op, "application/json", edit); err != nil || len(op.ids) != 0 {
		t.Fatalf("expiry marks: %v, %v", op.ids, err)
	}
	if err := allowWriter(upgrade(rollout.Canary), producer{}, op); err != nil {
		t.Errorf("expiry refused during an upgrade: %v", err)
	}
}

// What the standby cannot replay must be refused before it reaches the writer.
func TestUnreadableWritesAreRefused(t *testing.T) {
	for _, c := range []struct{ method, path, body string }{
		{"POST", "/indexes/jobs/documents/edit", `{"filter":"company = \"x\""}`},
		{"POST", "/indexes/jobs/documents/edit", `{"filter":"created_ts <= 5 AND NOT is_closed = true"}`},
		{"POST", "/indexes/jobs/documents/edit", `{"filter":"reality.class = \"fresh\" AND created_ts <= 5 AND NOT is_closed = true AND NOT is_duplicate = true","context":{}}`},
		{"POST", "/indexes/jobs/documents/edit", `{"filter":`},
		{"POST", "/indexes/jobs_rebuild/drain-audit", `{}`},
		{"POST", "/indexes/jobs/documents", `[{"title":"no id"}]`},
		{"POST", "/indexes/jobs/documents/delete-batch", `["x"]`},
		{"POST", "/swap-indexes", `[{"indexes":["jobs","companies"]}]`},
		{"POST", "/swap-indexes", `[{"indexes":["jobs","jobs"]}]`},
		{"PATCH", "/indexes/jobs", `{}`},
		{"POST", "/dumps", `{}`},
	} {
		if op, err := write(t, c.method, c.path, "", "application/json", c.body); err == nil || op.expiry {
			t.Errorf("%s %s %s passed as %+v", c.method, c.path, c.body, op)
		}
	}
}

func TestWriterRefusesWhatTheStandbyWouldMiss(t *testing.T) {
	drain, other := producer{release: "a", epoch: 2}, producer{}
	for _, c := range []struct {
		name, state string
		from        producer
		op          operation
		refused     string
	}{
		{"single server", rollout.Idle, other, operation{kind: "purge", index: "jobs"}, ""},
		{"replaced writer", rollout.Idle, producer{release: "a", epoch: 1}, operation{kind: "delete", index: "jobs"}, "no longer owns"},
		{"other release", rollout.Canary, producer{release: "b", epoch: 2}, operation{kind: "delete", index: "jobs"}, "no longer owns"},
		{"drain documents", rollout.Canary, drain, operation{kind: "replace", index: "jobs"}, ""},
		{"direct documents", rollout.Canary, other, operation{kind: "replace", index: "jobs"}, "queue the jobs"},
		{"direct delete", rollout.Canary, other, operation{kind: "delete", index: "jobs"}, ""},
		{"full rebuild", rollout.Canary, other, operation{kind: "create", index: "jobs_rebuild"}, "rebuild"},
		{"rebuild position", rollout.Canary, drain, operation{kind: "position", index: "jobs_rebuild"}, "rebuild"},
		{"jobs swap", rollout.Canary, other, operation{kind: "swap", index: "jobs_rebuild", swapped: "jobs"}, "rebuild"},
		{"jobs publication", rollout.Canary, drain, operation{kind: "publish", index: "jobs_rebuild", swapped: "jobs"}, "rebuild"},
		{"companies rebuild", rollout.Canary, other, operation{kind: "swap", index: "companies_rebuild", swapped: "companies"}, ""},
		{"company documents", rollout.Canary, other, operation{kind: "replace", index: "companies"}, "companies"},
		{"writer position", rollout.Canary, drain, operation{kind: "position", index: "jobs"}, ""},
		{"purge", rollout.Canary, drain, operation{kind: "purge", index: "jobs"}, "purge"},
		{"settings", rollout.Canary, other, operation{kind: "settings", index: "jobs"}, "settings"},
		{"drop", rollout.Canary, other, operation{kind: "drop", index: "jobs"}, "dropping"},
		{"unknown", rollout.Canary, drain, operation{kind: "new-kind", index: "jobs"}, "unknown"},
	} {
		err := allowWriter(upgrade(c.state), c.from, c.op)
		switch {
		case c.refused == "" && err != nil:
			t.Errorf("%s refused: %v", c.name, err)
		case c.refused != "" && (err == nil || !strings.Contains(err.Error(), c.refused)):
			t.Errorf("%s: want %q, got %v", c.name, c.refused, err)
		}
	}
}

func TestStandbyRouteNeedsAFenceToChangeLiveJobs(t *testing.T) {
	captured := rollout.Target{Release: "b", Capture: true}
	state := upgrade(rollout.Canary)
	for _, c := range []struct {
		name    string
		release string
		target  rollout.Target
		op      operation
		fenced  bool
		allowed bool
	}{
		{"writer", "a", captured, operation{kind: "create", index: "jobs_rebuild"}, true, false},
		{"not prepared", "b", rollout.Target{}, operation{kind: "create", index: "jobs_rebuild"}, false, false},
		{"build", "b", captured, operation{kind: "replace", index: "jobs_rebuild"}, false, true},
		{"publish build", "b", captured, operation{kind: "publish", index: "jobs_rebuild", swapped: "jobs"}, false, true},
		{"swap build", "b", captured, operation{kind: "swap", index: "jobs_rebuild", swapped: "jobs"}, false, true},
		{"build position", "b", captured, operation{kind: "position", index: "jobs_rebuild"}, false, true},
		{"drop rebuild", "b", captured, operation{kind: "drop", index: "jobs_rebuild"}, false, true},
		{"drop live", "b", captured, operation{kind: "drop", index: "jobs"}, true, false},
		{"follower", "b", captured, operation{kind: "merge", index: "jobs"}, true, true},
		{"unfenced", "b", captured, operation{kind: "merge", index: "jobs"}, false, false},
		{"position", "b", captured, operation{kind: "position", index: "jobs"}, true, true},
		{"unfenced position", "b", captured, operation{kind: "position", index: "jobs"}, false, false},
		{"companies", "b", captured, operation{kind: "replace", index: "companies"}, true, false},
		{"purge", "b", captured, operation{kind: "purge", index: "jobs"}, true, false},
	} {
		err := allowStandby(state, c.release, c.target, c.op, c.fenced)
		if (err == nil) != c.allowed {
			t.Errorf("%s: allowed=%v, got %v", c.name, c.allowed, err)
		}
	}
}

func TestOnlyUserReadsAreSplit(t *testing.T) {
	for _, c := range []struct {
		method, path, body string
		want               []string
	}{
		{"POST", "/indexes/jobs/search", `{}`, []string{"jobs"}},
		{"POST", "/indexes/companies/documents/fetch", `{}`, []string{"companies"}},
		{"POST", "/multi-search", `{"queries":[{"indexUid":"jobs"},{"indexUid":"jobs"},{"indexUid":"suggestions"}]}`, []string{"jobs", "suggestions"}},
		{"POST", "/multi-search", `{"queries":[{"indexUid":"jobs"},{"indexUid":"jobs_rebuild"}]}`, nil},
		{"POST", "/indexes/jobs/drain-audit", `{}`, nil},
		{"POST", "/indexes/jobs_rebuild/search", `{}`, nil},
		{"GET", "/indexes/jobs/search", ``, nil},
	} {
		if got := readIndexes(c.method, c.path, []byte(c.body)); !slices.Equal(got, c.want) {
			t.Errorf("%s %s %s: %v", c.method, c.path, c.body, got)
		}
	}
}

func TestOneQueryStaysOnOneRelease(t *testing.T) {
	first := cohort("/multi-search", []byte(`{"queries":[{"indexUid":"jobs","q":"go","filter":[["a = 1","b = 2"],"c = 3"],"limit":20}]}`))
	next := cohort("/multi-search", []byte(`{"queries":[{"q":"go","indexUid":"jobs","filter":["c = 3",["b = 2","a = 1"]],"offset":20,"limit":20}]}`))
	if first != next || first >= 100 {
		t.Fatalf("pages of one query split: %d and %d", first, next)
	}
	spread := map[uint32]bool{}
	for _, q := range []string{"go", "rust", "data", "lead", "ops", "web", "ml", "qa"} {
		spread[cohort("/indexes/jobs/search", []byte(`{"q":"`+q+`"}`))] = true
	}
	if len(spread) < 5 {
		t.Fatalf("different queries share buckets: %v", spread)
	}
}

func TestPendingRemovalsAreExcluded(t *testing.T) {
	ids := []int64{4, 5}
	const hidden = `id NOT IN [4,5]`
	for _, c := range []struct{ path, body, want string }{
		{"/indexes/jobs/search", `{"q":"go"}`, `{"filter":"` + hidden + `","q":"go"}`},
		{"/indexes/jobs/search", `{"filter":"a = 1 OR b = 2"}`, `{"filter":["a = 1 OR b = 2","` + hidden + `"]}`},
		{"/indexes/jobs/search", `{"filter":[["a = 1","b = 2"]]}`, `{"filter":[["a = 1","b = 2"],"` + hidden + `"]}`},
		{"/multi-search", `{"queries":[{"indexUid":"jobs"},{"indexUid":"companies"}]}`,
			`{"queries":[{"filter":"` + hidden + `","indexUid":"jobs"},{"indexUid":"companies"}]}`},
		{"/grouped", `{"facets":[{"filter":"a = 1"}],"q":"go"}`,
			`{"facets":[{"filter":["a = 1","` + hidden + `"]}],"filter":"` + hidden + `","q":"go"}`},
	} {
		got, err := exclude(c.path, []byte(c.body), ids)
		if err != nil || string(got) != c.want {
			t.Errorf("%s %s:\n got %s, %v\nwant %s", c.path, c.body, got, err, c.want)
		}
	}
	for _, body := range []string{`[]`, `{"filter":1}`} {
		if got, err := exclude("/indexes/jobs/search", []byte(body), ids); err == nil {
			t.Errorf("unreadable request %s passed as %s", body, got)
		}
	}
	for body, want := range map[string]bool{`{"ids":[1,2]}`: false, `{"ids":[1,5]}`: true, `{"limit":5}`: true, `nonsense`: true} {
		if got := fetchesAny([]byte(body), ids); got != want {
			t.Errorf("fetch %s: %v", body, got)
		}
	}
}

func TestShadowComparison(t *testing.T) {
	const writer = `{"hits":[{"id":1},{"id":2},{"id":3}],"estimatedTotalHits":3,"facetDistribution":{"a":{"x":3}}}`
	for _, c := range []struct {
		name, request, candidate string
		influx                   []int64
		want                     verdict
	}{
		{"same", `{}`, writer, nil, match},
		{"order", `{}`, `{"hits":[{"id":2},{"id":1},{"id":3}],"estimatedTotalHits":3,"facetDistribution":{"a":{"x":3}}}`, nil, orderOnly},
		{"other hit", `{}`, `{"hits":[{"id":1},{"id":2},{"id":4}],"estimatedTotalHits":3,"facetDistribution":{"a":{"x":3}}}`, nil, mismatch},
		{"count", `{}`, `{"hits":[{"id":1},{"id":2},{"id":3}],"estimatedTotalHits":4,"facetDistribution":{"a":{"x":3}}}`, nil, mismatch},
		{"facets", `{}`, `{"hits":[{"id":1},{"id":2},{"id":3}],"estimatedTotalHits":3,"facetDistribution":{"a":{"x":2}}}`, nil, mismatch},
		{"spelling", `{}`, `{"hits":[{"id":1},{"id":2},{"id":3}],"estimatedTotalHits":3,"facetDistribution":{"a":{"X":3}}}`, nil, match},
		{"count and spelling", `{}`, `{"hits":[{"id":1},{"id":2},{"id":3}],"estimatedTotalHits":3,"facetDistribution":{"a":{"X":2}}}`, nil, mismatch},
		{"name shown twice", `{}`, `{"hits":[{"id":1},{"id":2},{"id":3}],"estimatedTotalHits":3,"facetDistribution":{"a":{"x":3,"X":3}}}`, nil, mismatch},
		{"count split between spellings", `{}`, `{"hits":[{"id":1},{"id":2},{"id":3}],"estimatedTotalHits":3,"facetDistribution":{"a":{"x":1,"X":2}}}`, nil, match},
		{"count as text", `{}`, `{"hits":[{"id":1},{"id":2},{"id":3}],"estimatedTotalHits":3,"facetDistribution":{"a":{"x":"3"}}}`, nil, mismatch},
		{"change in flight", `{}`, `{"hits":[{"id":1},{"id":2},{"id":3},{"id":9}],"estimatedTotalHits":4,"facetDistribution":{"a":{"x":4}}}`, []int64{9}, match},
		{"later page in flight", `{"offset":20}`, `{"hits":[{"id":7}],"estimatedTotalHits":4}`, []int64{9}, match},
		{"not json", `{}`, `oops`, nil, mismatch},
		{"reality counts", `{}`, `{"hits":[{"id":1},{"id":2},{"id":3}],"estimatedTotalHits":3,"facetDistribution":{"a":{"x":3},"reality.class":{"stale":3}}}`, nil, match},
	} {
		influx := map[int64]bool{}
		for _, id := range c.influx {
			influx[id] = true
		}
		if got, detail := compareReplies([]byte(c.request), []byte(writer), []byte(c.candidate), influx); got != c.want {
			t.Errorf("%s: verdict %d (%s)", c.name, got, detail)
		}
	}
	for body, want := range map[string]bool{
		`{"filter":"reality.class = \"fresh\""}`:                                   true,
		`{"queries":[{"indexUid":"jobs"},{"filter":[["reality.class = stale"]]}]}`: true,
		`{"facets":[{"filter":"reality.class = stale"}],"q":"go"}`:                 true,
		`{"queries":[{"indexUid":"jobs","sort":["view_count:desc"]}]}`:             true,
		`{"facets":["reality.class"],"filter":"a = 1","sort":["posted_at:desc"]}`:  false,
	} {
		var request any
		if err := decodeJSON([]byte(body), &request); err != nil || lagging(request) != want {
			t.Errorf("lagging %s: %v, %v", body, lagging(request), err)
		}
	}
	multi := `{"queries":[{"indexUid":"jobs"}]}`
	if got, _ := compareReplies([]byte(multi), []byte(`{"results":[{"hits":[{"slug":"a"}]}]}`), []byte(`{"results":[{"hits":[{"slug":"b"}]}]}`), nil); got != mismatch {
		t.Errorf("multi-search: verdict %d", got)
	}
}

func TestMissingObservationsHoldTheStep(t *testing.T) {
	thresholds := thresholds{minRequests: 10, minAligned: 5, minDwell: time.Minute, ratio: 1.2, maxP99: time.Second}
	healthy := func() stats {
		s := stats{Requests: 10, Aligned: 5}
		for range 100 {
			s.Writer.add(10 * time.Millisecond)
			s.Candidate.add(10 * time.Millisecond)
		}
		return s
	}
	if reasons := healthy().gate(thresholds, time.Minute); len(reasons) != 0 {
		t.Fatalf("healthy step held: %v", reasons)
	}
	for _, c := range []struct {
		want   string
		dwell  time.Duration
		change func(*stats)
	}{
		{"observed for", time.Second, func(*stats) {}},
		{"candidate requests", time.Minute, func(s *stats) { s.Requests = 9 }},
		{"aligned data", time.Minute, func(s *stats) { s.Aligned = 0 }},
		{"mismatches", time.Minute, func(s *stats) { s.Mismatches = 1 }},
		{"candidate errors", time.Minute, func(s *stats) { s.Errors = 1 }},
		{"writer's", time.Minute, func(s *stats) {
			for range 20 {
				s.Candidate.add(100 * time.Millisecond)
			}
		}},
		{"budget", time.Minute, func(s *stats) {
			s.Writer, s.Candidate = nil, nil
			s.Candidate.add(2 * time.Second)
		}},
	} {
		s := healthy()
		c.change(&s)
		if reasons := strings.Join(s.gate(thresholds, c.dwell), "; "); !strings.Contains(reasons, c.want) {
			t.Errorf("want %q, got %q", c.want, reasons)
		}
	}
}

func TestMismatchesAreToleratedByRate(t *testing.T) {
	thresholds := thresholds{maxMismatch: 0.01, maxP99: time.Second, ratio: 1.2}
	for _, c := range []struct {
		compared, mismatches int64
		held                 bool
	}{{0, 1, false}, {0, 2, true}, {50, 1, false}, {1000, 10, false}, {1000, 11, true}} {
		s := stats{Compared: c.compared, Mismatches: c.mismatches}
		if got := strings.Contains(strings.Join(s.gate(thresholds, time.Minute), "; "), "mismatches"); got != c.held {
			t.Errorf("%d of %d: held %v, want %v", c.mismatches, c.compared, got, c.held)
		}
	}
}

// Neighbouring latency buckets are exactly 1.2 apart, so a candidate one bucket
// up is at the limit, not over it.
func TestAdjacentLatencyBucketsAreWithinTheRatio(t *testing.T) {
	thresholds := thresholds{maxP99: time.Hour, ratio: 1.2}
	for i := range buckets - 2 {
		s := stats{}
		s.Writer.add(bucketBound(i))
		s.Candidate.add(bucketBound(i + 1))
		if reasons := s.gate(thresholds, time.Minute); len(reasons) != 0 {
			t.Fatalf("bucket %d: %v", i, reasons)
		}
	}
}

func TestCandidateMustBeFitForEveryIndexItServes(t *testing.T) {
	now, before := time.Now(), time.Now().Add(-time.Hour)
	state := upgrade(rollout.Canary)
	fit := rollout.Target{Release: "b", Capture: true, Built: true, AttestedEpoch: 2, HeartbeatAt: &now, CompaniesBuiltAt: &now, SuggestionsBuiltAt: &now}
	targets := map[string]rollout.Target{"a": {CompaniesBuiltAt: &before, SuggestionsBuiltAt: &before}, "b": fit}
	indexes := []string{"jobs", "companies", "suggestions"}
	if reason := unfit(state, targets, indexes, time.Minute); reason != "" {
		t.Fatalf("fit candidate: %s", reason)
	}
	old := before.Add(-time.Second)
	for want, change := range map[string]func(*rollout.Target){
		"not captured":          func(t *rollout.Target) { t.Capture = false },
		"not built":             func(t *rollout.Target) { t.Built = false },
		"has not attested":      func(t *rollout.Target) { t.AttestedEpoch = 1 },
		"not running":           func(t *rollout.Target) { t.HeartbeatAt = &before },
		"follower: audit":       func(t *rollout.Target) { t.Error = "audit" },
		"companies are older":   func(t *rollout.Target) { t.CompaniesBuiltAt = nil },
		"suggestions are older": func(t *rollout.Target) { t.SuggestionsBuiltAt = &old },
	} {
		target := fit
		change(&target)
		changed := map[string]rollout.Target{"a": targets["a"], "b": target}
		if got := unfit(state, changed, indexes, time.Minute); !strings.Contains(got, want) {
			t.Errorf("want %q, got %q", want, got)
		}
	}
	// A handoff pauses writes, so a refused or stopped follower is no staler and
	// reads of a hung writer still reach the standby. The rest still applies.
	paused := upgrade(rollout.Promoting)
	refused := fit
	refused.Error, refused.HeartbeatAt = "409", &before
	if got := unfit(paused, map[string]rollout.Target{"a": targets["a"], "b": refused}, indexes, time.Minute); got != "" {
		t.Errorf("paused: %q", got)
	}
	refused.AttestedEpoch = 1
	if got := unfit(paused, map[string]rollout.Target{"a": targets["a"], "b": refused}, indexes, time.Minute); !strings.Contains(got, "has not attested") {
		t.Errorf("paused, unattested: %q", got)
	}
	// A rollback warns about what it brings back.
	if got := stale(targets["a"], fit); !reflect.DeepEqual(got, []string{"companies", "suggestions"}) {
		t.Errorf("stale: %v", got)
	}
}

func TestLateRepliesDoNotCountInTheNextStep(t *testing.T) {
	g := &gateway{epoch: 1, stepped: time.Unix(100, 0)}
	earlier, current := step{1, time.Unix(50, 0)}, step{1, time.Unix(100, 0)}
	// Three failures of an earlier step neither count nor withdraw the candidate
	// (withdrawing would reach for the database this gateway lacks).
	for range 3 {
		g.candidateFailed(t.Context(), earlier, "timeout")
	}
	g.observe(step{2, current.stepped}, func(s *stats) { s.Requests++ })
	if g.changed || g.stats.Errors != 0 || g.stats.Requests != 0 || g.failures.Load() != 0 {
		t.Fatalf("an earlier step's replies were counted: %+v, %d failures", g.stats, g.failures.Load())
	}
	g.candidateFailed(t.Context(), current, "timeout")
	if !g.changed || g.stats.Errors != 1 || g.failures.Load() != 1 {
		t.Fatalf("the current step's reply was dropped: %+v, %d failures", g.stats, g.failures.Load())
	}
}

func TestJobsReadsAreRecognisedByTheKeysTheEngineReads(t *testing.T) {
	jobs := [][2]string{
		{"/indexes/jobs/search", `{}`},
		{"/indexes/jobs_rebuild/search", `{}`},
		{"/indexes/jobs_rebuild/documents/fetch", `{}`},
		{"/multi-search", `{"queries":[{"indexUid":"jobs_rebuild"}]}`},
		{"/multi-search", `{"queries":[{"indexUid":"jobs","INDEXUID":"companies"}]}`},
		{"/multi-search", `{"queries":[1,{"indexUid":"jobs"}]}`},
	}
	for _, read := range jobs {
		if !readsJobs(http.MethodPost, read[0], []byte(read[1])) {
			t.Errorf("%s %s is not taken for a jobs read", read[0], read[1])
		}
	}
	other := [][2]string{
		{"/indexes/jobs/drain-audit", `{}`},
		{"/indexes/companies/search", `{}`},
		{"/multi-search", `{"queries":[{"indexUid":"companies"}]}`},
	}
	for _, read := range other {
		if readsJobs(http.MethodPost, read[0], []byte(read[1])) {
			t.Errorf("%s %s is taken for a jobs read", read[0], read[1])
		}
	}
	if got := readIndexes(http.MethodPost, "/multi-search", []byte(jobs[4][1])); !slices.Equal(got, []string{"jobs"}) {
		t.Errorf("a search of jobs covers %v", got)
	}
	excluded, err := exclude("/multi-search", []byte(jobs[3][1]), []int64{7})
	if err != nil || !strings.Contains(string(excluded), "id NOT IN [7]") {
		t.Errorf("the rebuild index is searched without exclusion: %s %v", excluded, err)
	}
}

func TestDocumentIDsTakeWhatTheEngineTakes(t *testing.T) {
	for body, want := range map[string][]int64{
		` {"id":1} `:           {1}, //nolint:gocritic // the spaces are the case
		`[{"id":1},{"id":2}]`:  {1, 2},
		`[{"id":5,"ID":7}]`:    {5},
		`[{"id":"6","Id":8}]`:  {6},
		`{"id":9,"iD":"oops"}`: {9},
	} {
		got, err := documentIDs("application/json", []byte(body))
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("%s names %v %v, want %v", body, got, err, want)
		}
	}
	if !fetchesAny([]byte(`{"ids":[7],"IDS":[1]}`), []int64{7}) {
		t.Error("a fetch of a pending removal passed under another key")
	}
}
