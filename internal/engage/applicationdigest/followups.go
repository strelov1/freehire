package applicationdigest

import (
	"sort"
	"time"

	"github.com/strelov1/freehire/internal/job/silence"
)

// application is one applied entry the store read for the follow-up verdict: the
// ingredients only, with no decision taken in the adapter.
type application struct {
	ID                                     int64
	RoleTitle, CompanySlug, JobSlug, Stage string
	LastActivityAt                         time.Time
	FollowedUpAt                           time.Time
	HasPendingSuggestion                   bool
}

// maxFollowups caps the follow-ups one mail offers, so a long-quiet account gets a list it
// will act on rather than its whole silent backlog.
const maxFollowups = 5

// followups picks the applications to offer a follow-up for: those the board would
// report silent, the longest silent first, at most maxFollowups. The verdict is the
// board's own (silence.StateFor) on the board's own activity clock
// (application_last_activity), so a follow-up offered here is one the tracking board is
// already flagging. An unconfirmed mail suggestion turns a silence claim into a question,
// and such an application is not offered. followed_up_at is carried beside the verdict
// and never inside it: a chase the candidate sent is not a reply.
func followups(apps []application, now time.Time) []Followup {
	silent := make([]application, 0, len(apps))
	for _, a := range apps {
		if silence.StateFor(a.Stage, silence.Days(now, a.LastActivityAt), a.HasPendingSuggestion) == silence.Silent {
			silent = append(silent, a)
		}
	}
	// Oldest activity first, by the timestamp rather than the whole-day count: applications
	// that share a day count must still be cut by which went quiet first.
	sort.Slice(silent, func(i, j int) bool {
		if !silent[i].LastActivityAt.Equal(silent[j].LastActivityAt) {
			return silent[i].LastActivityAt.Before(silent[j].LastActivityAt)
		}
		return silent[i].ID < silent[j].ID
	})
	if len(silent) > maxFollowups {
		silent = silent[:maxFollowups]
	}
	out := make([]Followup, 0, len(silent))
	for _, a := range silent {
		out = append(out, Followup{ID: a.ID, RoleTitle: a.RoleTitle, CompanySlug: a.CompanySlug, JobSlug: a.JobSlug, Stage: a.Stage, DaysSilent: silence.Days(now, a.LastActivityAt), FollowedUpAt: a.FollowedUpAt})
	}
	return out
}
