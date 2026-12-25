//go:build integration

package search

import (
	"context"
	"maps"
	"reflect"
	"strconv"
	"testing"
	"time"

	"github.com/meilisearch/meilisearch-go"

	"github.com/strelov1/freehire/internal/dict/skillvec"
	"github.com/strelov1/freehire/internal/job/jobreality"
	"github.com/strelov1/freehire/internal/job/jobview"
)

func TestIntegration_ExpireFreshChangesOnlyTheClassAndAge(t *testing.T) {
	ctx := context.Background()
	c := startMeili(t)
	if _, err := c.manager.ExperimentalFeatures().SetEditDocumentsByFunction(true).Update(ctx); err != nil {
		t.Fatal(err)
	}
	if err := c.EnsureIndex(ctx); err != nil {
		t.Fatal(err)
	}
	now := time.Now().Truncate(time.Second)
	window := jobreality.StaleAgeDays * 24 * time.Hour
	classify := func(age time.Duration, repost, mass int) *jobview.Reality {
		r := jobreality.Classify(jobreality.Input{Now: now, CreatedAt: now.Add(-age), RepostCount: repost, MassPostingCount: mass})
		return &jobview.Reality{Class: r.Class, AgeDays: r.Evidence.AgeDays, RepostCount: repost, MassPostingCount: mass}
	}
	var docs []JobDocument
	want := map[int64]*jobview.Reality{}
	add := func(age time.Duration, indexed, after *jobview.Reality, change func(*JobDocument)) {
		created := now.Add(-age)
		d := JobDocument{ID: int64(len(docs) + 1), CreatedTS: created.Unix(), Job: jobview.Job{Title: "Go engineer", Company: "Acme", CompanySlug: "acme"}}
		d.PublicSlug = "job-" + strconv.FormatInt(d.ID, 10)
		d.Reality = indexed
		d.Vectors = DocumentVectors{Skills: make([]float32, skillvec.Dimensions)}
		d.Vectors.Skills[d.ID] = 1
		if change != nil {
			change(&d)
		}
		docs, want[d.ID] = append(docs, d), after
	}
	const day = 24 * time.Hour
	// Indexed when a day old and now past the window: each must read as a rebuild now would write it.
	for _, age := range []time.Duration{window, window + 5*time.Hour, 40 * day} {
		add(age, classify(day, 1, 1), classify(age, 1, 1), nil)
	}
	add(window+day, classify(day, 4, 1), classify(window+day, 4, 1), nil)
	// Not past the window, never fresh, not listed, no class at all: left as they are.
	young, evergreen, closed := classify(window-time.Second, 1, 1), classify(40*day, 9, 5), classify(day, 1, 1)
	if young.Class != jobreality.ClassFresh || evergreen.Class != jobreality.ClassLikelyEvergreen {
		t.Fatalf("test data: young is %q, evergreen is %q", young.Class, evergreen.Class)
	}
	add(window-time.Second, young, young, nil)
	add(40*day, evergreen, evergreen, nil)
	add(40*day, closed, closed, func(d *JobDocument) { d.IsClosed = true })
	add(40*day, closed, closed, func(d *JobDocument) { d.IsDuplicate = true })
	add(40*day, nil, nil, nil)
	if err := c.IndexJobs(ctx, docs); err != nil {
		t.Fatal(err)
	}

	read := func(id int64) map[string]any {
		t.Helper()
		var raw map[string]any
		if err := c.facet.GetDocument(ctx, strconv.FormatInt(id, 10), &meilisearch.DocumentQuery{RetrieveVectors: true}, &raw); err != nil {
			t.Fatal(err)
		}
		return raw
	}
	before := map[int64]map[string]any{}
	for _, d := range docs {
		before[d.ID] = read(d.ID)
	}
	for run, wantChanged := range []int64{4, 0} { // the second run finds nothing left
		changed, err := c.ExpireFresh(ctx, now)
		if err != nil {
			t.Fatal(err)
		}
		if changed != wantChanged {
			t.Errorf("run %d changed %d documents, want %d", run+1, changed, wantChanged)
		}
	}
	for id, w := range want {
		expected := maps.Clone(before[id])
		if w != nil {
			reality := maps.Clone(expected["reality"].(map[string]any))
			reality["class"], reality["age_days"] = w.Class, float64(w.AgeDays)
			expected["reality"] = reality
		}
		if got := read(id); !reflect.DeepEqual(got, expected) {
			t.Errorf("document %d = %v\nwant %v", id, got["reality"], expected["reality"])
		}
	}
	for class, n := range map[string]int64{jobreality.ClassFresh: 1, jobreality.ClassStale: 4, jobreality.ClassLikelyEvergreen: 1} {
		res, err := c.FacetCounts(ctx, FacetParams{Filter: [][]string{{Eq(realityClassAttr, class)}}})
		if err != nil {
			t.Fatal(err)
		}
		if res.Total != n {
			t.Errorf("filter on %q finds %d, want %d", class, res.Total, n)
		}
	}
}
