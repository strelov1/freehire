package facetidx

import (
	"errors"
	"fmt"
	"math/rand"
	"os"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/RoaringBitmap/roaring/v2"
	"github.com/strelov1/freehire/internal/platform/json"
)

// TestEvalCacheEvaluatesOnce: callers of one key at the same time share one evaluation.
func TestEvalCacheEvaluatesOnce(t *testing.T) {
	c := newEvalCache()
	var calls atomic.Int32
	release := make(chan struct{})
	eval := func() (*roaring.Bitmap, error) {
		calls.Add(1)
		<-release
		return roaring.BitmapOf(1, 2, 3), nil
	}
	var wg sync.WaitGroup
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			bm, err := c.get("k", eval)
			if err != nil || bm.GetCardinality() != 3 {
				t.Errorf("got %v, %v", bm, err)
			}
		}()
	}
	for calls.Load() == 0 {
		// wait until the first caller is evaluating, so the rest find its entry
	}
	close(release)
	wg.Wait()
	if n := calls.Load(); n != 1 {
		t.Fatalf("evaluated %d times, want 1", n)
	}
}

// TestEvalCacheDropsErrors: a failed evaluation is retried by the next caller.
func TestEvalCacheDropsErrors(t *testing.T) {
	c := newEvalCache()
	boom := errors.New("boom")
	if _, err := c.get("k", func() (*roaring.Bitmap, error) { return nil, boom }); !errors.Is(err, boom) {
		t.Fatalf("err = %v, want boom", err)
	}
	bm, err := c.get("k", func() (*roaring.Bitmap, error) { return roaring.BitmapOf(7), nil })
	if err != nil || !bm.Contains(7) {
		t.Fatalf("retry got %v, %v", bm, err)
	}
}

// TestCachedAnswersStableAndPerGeneration: asking twice gives the same answer (a cached
// bitmap is never modified by a reader), and a batch's next generation sees the change.
func TestCachedAnswersStableAndPerGeneration(t *testing.T) {
	st := NewStore(build(t,
		`{"id":1,"work_mode":"remote","skills":["go"],"posted_ts":10}`,
		`{"id":2,"work_mode":"onsite","skills":["go","sql"],"posted_ts":20}`,
		`{"id":3,"work_mode":"remote","skills":["sql"],"posted_ts":30}`,
	))
	filter := [][]string{{`skills = "go"`, `skills = "sql"`}, {`posted_ts >= 15`}}
	facets := []string{"work_mode", "skills"}
	first, err := st.Current().Facets(filter, facets)
	if err != nil {
		t.Fatal(err)
	}
	for range 3 {
		again, err := st.Current().Facets(filter, facets)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(first, again) {
			t.Fatalf("second answer differs:\n%+v\n%+v", again, first)
		}
	}
	if first.Total != 2 {
		t.Fatalf("total = %d, want 2", first.Total)
	}

	mustApply(t, st, Batch{Upserts: [][]byte{[]byte(`{"id":4,"work_mode":"hybrid","skills":["go"],"posted_ts":40}`)}})
	after, err := st.Current().Facets(filter, facets)
	if err != nil {
		t.Fatal(err)
	}
	if after.Total != 3 || after.Distribution["work_mode"]["hybrid"] != 1 {
		t.Fatalf("after the batch: %+v, want total 3 with one hybrid", after)
	}
}

// TestPageScale times one search page the way the API asks for it: the grand total plus one
// call per facet, all at once, each under the page filter minus that facet's own group. Run
// with FACETD_SCALE=1; it reports the page with and without the per-generation cache.
func TestPageScale(t *testing.T) {
	if os.Getenv("FACETD_SCALE") == "" {
		t.Skip("set FACETD_SCALE=1")
	}
	r := rand.New(rand.NewSource(3)) //nolint:gosec // reproducible synthetic catalogue
	bld := NewBuilder()
	zipf := rand.NewZipf(r, 1.1, 4, 399)
	for id := int64(1); id <= 1_000_000; id++ {
		var sk []string
		for i := 3 + r.Intn(8); i > 0; i-- {
			sk = append(sk, fmt.Sprintf("s%d", zipf.Uint64()))
		}
		doc := map[string]any{
			"id": id, "skills": sk, "posted_ts": r.Intn(1000),
			"work_mode":    []string{"remote", "onsite", "hybrid"}[r.Intn(3)],
			"company_slug": fmt.Sprintf("co%d", r.Intn(50000)),
			"cities":       []string{fmt.Sprintf("city%d", r.Intn(3000))},
			"enrichment":   map[string]any{"seniority": []string{"junior", "middle", "senior", "lead"}[r.Intn(4)]},
		}
		raw, _ := json.Marshal(doc)
		if err := bld.Add(raw); err != nil {
			t.Fatal(err)
		}
	}
	ix := bld.Build()

	var skills []string
	for i := range 50 {
		skills = append(skills, fmt.Sprintf(`skills = "s%d"`, i))
	}
	groups := map[string][]string{
		"skills":               skills,
		"posted_ts":            {`posted_ts >= 300`},
		"work_mode":            {`work_mode = "remote"`, `work_mode = "hybrid"`},
		"enrichment.seniority": {`enrichment.seniority = "senior"`, `enrichment.seniority NOT EXISTS`},
	}
	without := func(attr string) [][]string {
		var f [][]string
		for a, g := range groups {
			if a != attr {
				f = append(f, g)
			}
		}
		return f
	}
	attrs := []string{"skills", "work_mode", "enrichment.seniority", "company_slug", "cities"}
	page := func(ix *Index) time.Duration {
		t0 := time.Now()
		var wg sync.WaitGroup
		for i := 0; i <= len(attrs)*5; i++ { // ~26 calls, as a real page sends
			wg.Add(1)
			go func() {
				defer wg.Done()
				if i == 0 {
					_, _ = ix.Facets(without(""), nil)
					return
				}
				a := attrs[i%len(attrs)]
				_, _ = ix.Facets(without(a), []string{a})
			}()
		}
		wg.Wait()
		return time.Since(t0)
	}
	uncached := *ix
	uncached.cache = nil
	for round := range 3 {
		cached := *ix
		cached.cache = newEvalCache() // a fresh generation each round: no warm entries
		t.Logf("round %d: page without cache %v, with cache %v", round, page(&uncached), page(&cached))
	}
}

// TestGroupKeysUnambiguous: a fragment holding the old separator byte must not reuse the
// cached answer of the two-fragment group it spells; it is still rejected as unsupported.
func TestGroupKeysUnambiguous(t *testing.T) {
	ix := build(t, `{"id":1,"work_mode":"remote","skills":["go"]}`)
	a, b := `skills = "go"`, `work_mode = "remote"`
	if _, err := ix.Facets([][]string{{a, b}}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := ix.Facets([][]string{{a + "\x00" + b}}, nil); !errors.Is(err, ErrUnsupportedFilter) {
		t.Fatalf("err = %v, want ErrUnsupportedFilter", err)
	}
}

// TestEvalCacheCountsKeys: keys count toward the budget, and an entry larger than the whole
// budget is answered but not kept.
func TestEvalCacheCountsKeys(t *testing.T) {
	c := newEvalCache()
	empty := func() (*roaring.Bitmap, error) { return roaring.New(), nil }
	big := string(make([]byte, evalCacheMaxBytes))
	if _, err := c.get(big, empty); err != nil {
		t.Fatal(err)
	}
	if len(c.m) != 0 || c.bytes != 0 {
		t.Fatalf("kept an over-budget entry: %d entries, %d bytes", len(c.m), c.bytes)
	}
	if _, err := c.get("small", empty); err != nil {
		t.Fatal(err)
	}
	if c.bytes < uint64(len("small")) {
		t.Fatalf("bytes = %d, want the key counted", c.bytes)
	}
}

func TestEvalCacheRetainsInFlightEntryOnReset(t *testing.T) {
	c := newEvalCache()
	c.bytes = evalCacheMaxBytes
	started := make(chan struct{})
	release := make(chan struct{})
	done := make(chan struct{})
	defer func() {
		close(release)
		<-done
	}()
	go func() {
		defer close(done)
		_, _ = c.get("in-flight", func() (*roaring.Bitmap, error) {
			close(started)
			<-release
			return roaring.BitmapOf(1), nil
		})
	}()
	<-started

	if _, err := c.get("finished", func() (*roaring.Bitmap, error) {
		return roaring.BitmapOf(2), nil
	}); err != nil {
		t.Fatal(err)
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m["in-flight"] == nil {
		t.Fatal("cache reset removed the running evaluation")
	}
}
