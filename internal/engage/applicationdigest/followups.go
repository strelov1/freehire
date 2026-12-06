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
	out := make([]Followup, 0, len(apps))
	for _, a := range apps {
		days := silence.Days(now, a.LastActivityAt)
		if silence.StateFor(a.Stage, days, a.HasPendingSuggestion) != silence.Silent {
			continue
		}
		out = append(out, Followup{ID: a.ID, RoleTitle: a.RoleTitle, CompanySlug: a.CompanySlug, JobSlug: a.JobSlug, Stage: a.Stage, DaysSilent: days, FollowedUpAt: a.FollowedUpAt})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].DaysSilent == out[j].DaysSilent {
			return out[i].ID < out[j].ID
		}
		return out[i].DaysSilent > out[j].DaysSilent
	})
	if len(out) > maxFollowups {
		out = out[:maxFollowups]
	}
	return out
}
