package applicationdigest

import (
	"testing"
	"time"
)

func TestFollowupsExcludePendingAndTakeFiveOldest(t *testing.T) {
	now := time.Date(2030, 1, 7, 12, 0, 0, 0, time.UTC)
	var apps []application
	for i := int64(0); i < 8; i++ {
		apps = append(apps, application{ID: i, Stage: "applied", LastActivityAt: now.AddDate(0, 0, -30-int(i)), HasPendingSuggestion: i == 7})
	}
	got := followups(apps, now)
	if len(got) != maxFollowups || got[0].ID != 6 || got[4].ID != 2 {
		t.Fatalf("followups=%+v", got)
	}
}

// Applications silent for the same whole number of days are still cut by which went quiet
// first, not by id.
func TestFollowupsCutByTimestampWithinADay(t *testing.T) {
	now := time.Date(2030, 1, 7, 12, 0, 0, 0, time.UTC)
	var apps []application
	for i := int64(1); i <= 6; i++ {
		// id 1 is the most recent within day 30, id 6 the oldest.
		apps = append(apps, application{ID: i, Stage: "applied", LastActivityAt: now.AddDate(0, 0, -30).Add(-time.Duration(i) * time.Hour)})
	}
	got := followups(apps, now)
	if len(got) != maxFollowups || got[0].ID != 6 || got[4].ID != 2 {
		t.Fatalf("followups=%+v, want ids 6..2", got)
	}
}

// A recent activity keeps an application off the list: the clock is the board's.
func TestFollowupsSkipRecentActivity(t *testing.T) {
	now := time.Date(2030, 1, 7, 12, 0, 0, 0, time.UTC)
	if got := followups([]application{{ID: 1, Stage: "applied", LastActivityAt: now.AddDate(0, 0, -1)}}, now); len(got) != 0 {
		t.Fatalf("followups=%+v, want none", got)
	}
}

func TestWeekUsesLocalMonday(t *testing.T) {
	at := time.Date(2030, 1, 7, 1, 0, 0, 0, time.UTC)
	got := localWeek(Candidate{Timezone: "America/Sao_Paulo"}, at)
	if got.Time.Format("2006-01-02") != "2029-12-31" {
		t.Fatal(got)
	}
}
