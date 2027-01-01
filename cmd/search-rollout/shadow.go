package main

import (
	"bytes"
	"fmt"
	"maps"
	"math"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/strelov1/freehire/internal/platform/json"
)

type verdict int

const (
	match verdict = iota
	orderOnly
	mismatch
)

// Each release refreshes these on its own clock. The writer's freshness expiry
// changes timedAttr with age alone and reaches the standby rounds later, and the
// writer publishes steppedAttr only as it crosses a step. Neither timedAttr's
// counts nor a read that filters or sorts by them can tell releases apart.
const (
	timedAttr   = "reality.class"
	steppedAttr = "view_count"
)

// lagging reports a request whose answer depends on one of them.
func lagging(request any) bool {
	switch v := request.(type) {
	case map[string]any:
		for key, item := range v {
			attr := map[string]string{"filter": timedAttr, "sort": steppedAttr}[key]
			if attr == "" {
				if lagging(item) {
					return true
				}
			} else if value, _ := json.Marshal(item); bytes.Contains(value, []byte(attr)) {
				return true
			}
		}
	case []any:
		return slices.ContainsFunc(v, lagging)
	}
	return false
}

// settled is the part of facets that two releases must agree on: no timedAttr,
// and names in one letter case. Whether a release shows "Austin" or "austin"
// depends on every job it has held, even those that are gone.
func settled(facets any) any {
	m, ok := facets.(map[string]any)
	if !ok {
		return facets
	}
	m = maps.Clone(m)
	delete(m, timedAttr)
	for attr, values := range m {
		if counts, ok := values.(map[string]any); ok {
			m[attr] = folded(counts)
		}
	}
	return m
}

// folded adds up the counts of names that differ only by letter case. With a
// value that is not a number it leaves everything as it is.
func folded(counts map[string]any) any {
	sums := make(map[string]float64, len(counts))
	for name, value := range counts {
		n, ok := value.(json.Number)
		if !ok {
			return counts
		}
		sums[strings.ToLower(name)] += number(n)
	}
	return sums
}

// compareReplies checks a candidate reply against the writer's for the same
// request. influx holds jobs with an unapplied change on either side; a page
// past the first can shift around them, so only its counts are compared then.
func compareReplies(request, writer, candidate []byte, influx map[int64]bool) (verdict, string) {
	var w, c map[string]any
	if err := decodeJSON(writer, &w); err != nil {
		return mismatch, "writer reply is not an object"
	}
	if err := decodeJSON(candidate, &c); err != nil {
		return mismatch, "candidate reply is not an object"
	}
	var payload map[string]any
	_ = decodeJSON(request, &payload)
	queries, _ := payload["queries"].([]any)
	wr, multi := w["results"].([]any)
	cr, _ := c["results"].([]any)
	// documents/fetch also answers with "results"; only a multi-search has queries.
	if !multi || queries == nil {
		return compareResult(payload, w, c, influx)
	}
	if len(wr) != len(cr) {
		return mismatch, "different result counts"
	}
	worst, detail := match, ""
	for i := range wr {
		x, _ := wr[i].(map[string]any)
		y, _ := cr[i].(map[string]any)
		var query map[string]any
		if i < len(queries) {
			query, _ = queries[i].(map[string]any)
		}
		if v, d := compareResult(query, x, y, influx); v > worst {
			worst, detail = v, d
		}
	}
	return worst, detail
}

func compareResult(query, w, c map[string]any, influx map[int64]bool) (verdict, string) {
	for _, key := range []string{"estimatedTotalHits", "totalHits", "total"} {
		x, y := number(w[key]), number(c[key])
		if math.Abs(x-y) > float64(len(influx)) {
			return mismatch, fmt.Sprintf("%s %g != %g with %d changes in flight", key, x, y, len(influx))
		}
	}
	if len(influx) == 0 {
		for _, key := range []string{"facetDistribution", "facetStats"} {
			if !reflect.DeepEqual(settled(w[key]), settled(c[key])) {
				return mismatch, key + " differ"
			}
		}
	}
	a, b := hitKeys(w, influx), hitKeys(c, influx)
	if len(influx) > 0 && paged(query) {
		return match, ""
	}
	if d := len(a) - len(b); d > len(influx) || -d > len(influx) {
		return mismatch, fmt.Sprintf("hit counts %d != %d", len(a), len(b))
	}
	if len(influx) > 0 {
		n := min(len(a), len(b))
		a, b = a[:n], b[:n]
	}
	if slices.Equal(a, b) {
		return match, ""
	}
	x, y := slices.Clone(a), slices.Clone(b)
	slices.Sort(x)
	slices.Sort(y)
	if slices.Equal(x, y) {
		return orderOnly, "order differs"
	}
	return mismatch, fmt.Sprintf("hits differ: %v != %v", head(a), head(b))
}

// paged reports a window after the first, federated searches included.
func paged(query map[string]any) bool {
	federation, _ := query["federation"].(map[string]any)
	return number(query["offset"]) > 0 || number(query["page"]) > 1 || number(federation["offset"]) > 0
}

func head(keys []string) []string { return keys[:min(len(keys), 10)] }

// hitKeys identifies each hit, leaving out jobs with changes in flight.
func hitKeys(result map[string]any, influx map[int64]bool) []string {
	list, ok := result["hits"].([]any)
	if !ok {
		list, _ = result["results"].([]any)
	}
	keys := make([]string, 0, len(list))
	for _, item := range list {
		hit, _ := item.(map[string]any)
		if id, ok := hit["id"].(json.Number); ok {
			if n, err := id.Int64(); err == nil && influx[n] {
				continue
			}
			keys = append(keys, id.String())
			continue
		}
		if slug, ok := hit["slug"].(string); ok {
			keys = append(keys, slug)
			continue
		}
		data, _ := json.Marshal(item)
		keys = append(keys, string(data))
	}
	return keys
}

func number(value any) float64 {
	switch v := value.(type) {
	case json.Number:
		f, _ := v.Float64()
		return f
	case float64:
		return v
	case string:
		f, _ := strconv.ParseFloat(v, 64)
		return f
	}
	return 0
}

// histogram counts latencies in buckets 1ms·1.2^i, the last one unbounded.
type histogram []int64

const buckets = 57

func bucketBound(i int) time.Duration {
	return time.Duration(float64(time.Millisecond) * math.Pow(1.2, float64(i)))
}

func (h *histogram) add(d time.Duration) {
	if len(*h) < buckets {
		*h = append(*h, make([]int64, buckets-len(*h))...)
	}
	i := 0
	for i < buckets-1 && d > bucketBound(i) {
		i++
	}
	(*h)[i]++
}

// quantile is the upper bound of the bucket holding q of the samples.
func (h histogram) quantile(q float64) time.Duration {
	var total int64
	for _, n := range h {
		total += n
	}
	if total == 0 {
		return 0
	}
	rank := int64(math.Ceil(q * float64(total)))
	var seen int64
	for i, n := range h {
		seen += n
		if seen >= rank {
			return bucketBound(i)
		}
	}
	return bucketBound(len(h) - 1)
}

// stats are one share step's observations, stored in searchdb_rollout.stats.
type stats struct {
	Compared   int64     `json:"compared"`
	Aligned    int64     `json:"aligned"`
	OrderOnly  int64     `json:"orderOnly"`
	Mismatches int64     `json:"mismatches"`
	Requests   int64     `json:"requests"` // answered by or shadowed to the candidate
	Errors     int64     `json:"errors"`
	Fallbacks  int64     `json:"fallbacks"` // the candidate was unfit; the writer answered
	Failovers  int64     `json:"failovers"` // the writer failed; the fresh standby answered
	Writer     histogram `json:"writer"`
	Candidate  histogram `json:"candidate"`
	Sample     string    `json:"sample,omitempty"`
}

// thresholds gate a step to a larger share.
type thresholds struct {
	minRequests int64
	minAligned  int64
	minDwell    time.Duration
	ratio       float64
	maxP99      time.Duration
	maxMismatch float64
}

// tolerated is how many mismatching comparisons rate allows so far. The floor
// of 100 lets an allowed rate apply from the first comparison.
func (s stats) tolerated(rate float64) int64 { return int64(rate * float64(max(s.Compared, 100))) }

// gate returns why the observations do not yet allow a larger share. Missing
// samples hold the step.
func (s stats) gate(t thresholds, dwell time.Duration) []string {
	var reasons []string
	note := func(format string, args ...any) { reasons = append(reasons, fmt.Sprintf(format, args...)) }
	if dwell < t.minDwell {
		note("observed for %s, need %s", dwell.Round(time.Second), t.minDwell)
	}
	if s.Requests < t.minRequests {
		note("%d candidate requests, need %d", s.Requests, t.minRequests)
	}
	if s.Aligned < t.minAligned {
		note("%d comparisons on aligned data, need %d", s.Aligned, t.minAligned)
	}
	if allowed := s.tolerated(t.maxMismatch); s.Mismatches > allowed {
		note("%d mismatches, %d tolerated: %s", s.Mismatches, allowed, s.Sample)
	}
	if s.Errors > 0 {
		note("%d candidate errors", s.Errors)
	}
	for _, q := range []float64{0.95, 0.99} {
		w, c := s.Writer.quantile(q), s.Candidate.quantile(q)
		// Buckets are 1.2 apart, but their bounds are rounded to the nanosecond.
		if w > 0 && float64(c) > float64(w)*t.ratio*(1+1e-6) {
			note("p%d %s exceeds %.1fx the writer's %s", int(q*100), c, t.ratio, w)
		}
	}
	if p99 := s.Candidate.quantile(0.99); p99 > t.maxP99 {
		note("p99 %s exceeds the budget %s", p99, t.maxP99)
	}
	return reasons
}
