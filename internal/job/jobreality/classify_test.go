package jobreality

import (
	"testing"
	"time"
)

var now = time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

// base is an ordinary fresh, unique, active posting. Tests mutate one axis.
func base() Input {
	return Input{
		Now:              now,
		CreatedAt:        now.Add(-2 * 24 * time.Hour),
		PostedAt:         now.Add(-2 * 24 * time.Hour),
		HasPostedAt:      true,
		RepostCount:      1,
		MassPostingCount: 1,
		HasEvergreenText: false,
	}
}

func daysAgo(d int) time.Time { return now.Add(-time.Duration(d) * 24 * time.Hour) }

func TestClassify_FreshWhenNewAndNoSignals(t *testing.T) {
	res := Classify(base())
	if res.Class != ClassFresh {
		t.Errorf("class = %q, want %q", res.Class, ClassFresh)
	}
	if res.Evidence.AgeDays != 2 {
		t.Errorf("ageDays = %d, want 2", res.Evidence.AgeDays)
	}
}

func TestClassify_StaleWhenLongOpenButNoOtherSignal(t *testing.T) {
	in := base()
	in.CreatedAt, in.PostedAt = daysAgo(240), daysAgo(240)
	res := Classify(in)
	if res.Class != ClassStale {
		t.Errorf("class = %q, want %q", res.Class, ClassStale)
	}
}

// Age alone must NEVER reach the verdict — a genuinely hard-to-fill senior role open
// a long time is not evergreen.
func TestClassify_AgeAloneIsNotEvergreen(t *testing.T) {
	in := base()
	in.CreatedAt, in.PostedAt = daysAgo(400), daysAgo(400)
	if res := Classify(in); res.Class == ClassLikelyEvergreen {
		t.Errorf("age alone reached %q", ClassLikelyEvergreen)
	}
}

func TestClassify_LikelyEvergreenOnConvergence(t *testing.T) {
	in := base()
	in.CreatedAt, in.PostedAt = daysAgo(240), daysAgo(240)
	in.RepostCount = 6
	in.HasEvergreenText = true
	res := Classify(in)
	if res.Class != ClassLikelyEvergreen {
		t.Errorf("class = %q, want %q", res.Class, ClassLikelyEvergreen)
	}
	if res.Evidence.RepostCount != 6 {
		t.Errorf("evidence repostCount = %d, want 6", res.Evidence.RepostCount)
	}
}

// Two independent signals (old age + mass-posting) are enough — the convergence gate
// is exactly two. MassPostingCount is a subset of RepostCount (open ⊆ any-status), so
// a valid all-concurrent spray sets both equal; the repost signal (historical churn)
// stays silent here, proving mass-posting counts as one signal, not two.
func TestClassify_TwoSignalsConverge(t *testing.T) {
	in := base()
	in.CreatedAt, in.PostedAt = daysAgo(120), daysAgo(120)
	in.RepostCount, in.MassPostingCount = 8, 8
	if res := Classify(in); res.Class != ClassLikelyEvergreen {
		t.Errorf("class = %q, want %q (old age + mass-posting)", res.Class, ClassLikelyEvergreen)
	}
}

// A concurrent mass-posting on its own — no age, no history, no text — must NOT reach
// the verdict: mass-posting is a single signal and the gate needs convergence.
func TestClassify_MassPostingAloneIsNotEvergreen(t *testing.T) {
	in := base() // age 2 days, RepostCount default bumped to match mass below
	in.RepostCount, in.MassPostingCount = 8, 8
	if res := Classify(in); res.Class == ClassLikelyEvergreen {
		t.Errorf("mass-posting alone reached %q", ClassLikelyEvergreen)
	}
}

// A recent posted date over an old first-seen is recorded as fake-freshness evidence,
// but on its own (only the old-age signal) it does not brand the job evergreen.
func TestClassify_FakeFreshnessRecordedNotVerdict(t *testing.T) {
	in := base()
	in.CreatedAt = daysAgo(240)
	in.PostedAt, in.HasPostedAt = daysAgo(1), true
	res := Classify(in)
	if !res.Evidence.IsFakeFreshness {
		t.Error("expected FakeFreshness evidence when posted recent but first-seen old")
	}
	if res.Class == ClassLikelyEvergreen {
		t.Errorf("fake-freshness alone reached %q", ClassLikelyEvergreen)
	}
}

func TestClassify_NoFakeFreshnessWhenPostedMatchesFirstSeen(t *testing.T) {
	in := base()
	in.CreatedAt, in.PostedAt = daysAgo(240), daysAgo(240)
	if res := Classify(in); res.Evidence.IsFakeFreshness {
		t.Error("did not expect FakeFreshness when posted date matches first-seen")
	}
}

func TestClassify_Deterministic(t *testing.T) {
	in := base()
	in.CreatedAt = daysAgo(200)
	in.RepostCount, in.MassPostingCount, in.HasEvergreenText = 4, 6, true
	if Classify(in) != Classify(in) { //nolint:staticcheck // SA4000: intentional determinism check, calling twice is the point
		t.Error("classification not deterministic for identical input")
	}
}

func TestExportedAgesAreWhereClassifyChanges(t *testing.T) {
	created := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	at := func(days int, in Input) Result {
		in.Now, in.CreatedAt = created.Add(time.Duration(days)*24*time.Hour), created
		in.RepostCount, in.MassPostingCount = max(in.RepostCount, 1), max(in.MassPostingCount, 1)
		return Classify(in)
	}
	// Alone, or with the one signal a fresh job may carry: fresh turns to stale and nothing else,
	// which is what lets the index be corrected from the age alone.
	for name, in := range map[string]Input{
		"no signal":   {},
		"reposted":    {RepostCount: 1 + repostThreshold},
		"mass-posted": {RepostCount: massThreshold, MassPostingCount: massThreshold},
	} {
		if before, after := at(StaleAgeDays-1, in).Class, at(StaleAgeDays, in).Class; before != ClassFresh || after != ClassStale {
			t.Errorf("%s: class goes %q -> %q at day %d, want fresh -> stale", name, before, after, StaleAgeDays)
		}
	}
	// An evergreen marker makes "old" the second signal, so its crossing shows.
	evergreen := Input{HasEvergreenText: true}
	if before, after := at(OldAgeDays-1, evergreen).Class, at(OldAgeDays, evergreen).Class; before != ClassStale || after != ClassLikelyEvergreen {
		t.Errorf("class goes %q -> %q at day %d, want stale -> likely-evergreen", before, after, OldAgeDays)
	}
	// The posted date matters only to a job already old, and stops mattering at StaleAgeDays.
	for _, tc := range []struct {
		age, postedAge int
		want           bool
	}{
		{OldAgeDays, StaleAgeDays - 1, true},
		{OldAgeDays, StaleAgeDays, false},
		{OldAgeDays - 1, StaleAgeDays - 1, false},
	} {
		in := Input{HasPostedAt: true, PostedAt: created.Add(time.Duration(tc.age-tc.postedAge) * 24 * time.Hour)}
		if got := at(tc.age, in).Evidence.IsFakeFreshness; got != tc.want {
			t.Errorf("fake freshness at age %d, posted %d days ago = %t, want %t", tc.age, tc.postedAge, got, tc.want)
		}
	}
}
