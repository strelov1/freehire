package sweep

import (
	"fmt"
	"strconv"
	"time"
)

// BodyRefresh is the resolved "re-read a stale body" policy: how old a stored body may be
// before a hydrating crawl fetches it again, and which slice of the catalogue this run takes.
// See dbStore.ExistingExternalIDs and migration 0144.
type BodyRefresh struct {
	// Cutoff is the age boundary: a row hydrated before it is stale. Meaningless while
	// disabled, since slot then matches nothing.
	Cutoff time.Time
	// Slices is how many runs a full sweep of the catalogue takes; always positive, because
	// it is a modulus.
	Slices int64
	// Slot is the slice this run takes, or BodyRefreshDisabledSlot.
	Slot int64
}

// BodyRefreshDisabledSlot is a slot no row can hash to: the predicate computes
// abs(hashtext(external_id)) % slices, which is never negative. Disabling the feature is
// therefore a parameter value rather than a second query, so there is one predicate to reason
// about and no branch that could disagree with the other.
const BodyRefreshDisabledSlot = -1

// bodyRefreshDefaultSlices is how many runs a full sweep takes when BODY_REFRESH_SLICE is unset.
const bodyRefreshDefaultSlices = 30

func (b BodyRefresh) Enabled() bool { return b.Slot != BodyRefreshDisabledSlot }

// BodyRefreshFor resolves BODY_REFRESH_DAYS and BODY_REFRESH_SLICE.
//
// It exists because a hydrating adapter fetches a posting's detail only while the catalogue
// does not already hold it: once stored, a posting's body is never read again, so an employer
// editing their own posting — adding "this position is 100% on-site", moving the location,
// stating a salary — reaches us never (freehire#2555). BODY_REFRESH_DAYS is how old a stored
// body may get before the next crawl re-reads it.
//
// Unset means disabled, and that is the shipped default: turning this on costs one detail
// request per re-read posting against a host whose crawl fleet is already its own bottleneck,
// so it is enabled deliberately, one provider at a time, with the cost watched. A set value
// must be a positive number of days — an unparseable one fails the run rather than quietly
// crawling as before, which is the same contract every other hand-set knob here has.
//
// BODY_REFRESH_SLICE bounds one run: a posting belongs to one slice for its whole life, and a
// run takes the slice named by the day of the year, so a full sweep takes SLICE days and no
// single run faces a provider's entire catalogue (1.27M postings on workday). Setting it
// without BODY_REFRESH_DAYS is an error rather than a no-op: a knob that silently does nothing
// reads exactly like a refresh that found nothing to refresh.
func BodyRefreshFor(days, slice string, now time.Time) (BodyRefresh, error) {
	if days == "" {
		if slice != "" {
			return BodyRefresh{}, fmt.Errorf("BODY_REFRESH_SLICE=%q has no effect without BODY_REFRESH_DAYS", slice)
		}
		return BodyRefresh{Slices: 1, Slot: BodyRefreshDisabledSlot}, nil
	}
	n, err := strconv.Atoi(days)
	if err != nil || n <= 0 {
		return BodyRefresh{}, fmt.Errorf("BODY_REFRESH_DAYS must be a positive number of days, got %q", days)
	}
	slices := int64(bodyRefreshDefaultSlices)
	if slice != "" {
		s, err := strconv.Atoi(slice)
		if err != nil || s <= 0 {
			return BodyRefresh{}, fmt.Errorf("BODY_REFRESH_SLICE must be a positive number of runs, got %q", slice)
		}
		slices = int64(s)
	}
	return BodyRefresh{
		Cutoff: now.AddDate(0, 0, -n),
		Slices: slices,
		Slot:   sliceOfDay(now, slices),
	}, nil
}

// deadlineReadLive is the day the application deadline read by freehire#4052 was live.
var deadlineReadLive = time.Date(2026, 11, 4, 0, 0, 0, 0, time.UTC)

// detailFieldAdded names the hydrating providers whose adapter learned to read a new field from
// the posting's DETAIL, with the day that reading was live. Such a fix reaches new postings on
// the next crawl and stored ones never, because a stored posting's detail is not fetched again:
// freehire#4052 taught five of them to read the application deadline, and every posting they
// already held went on showing none (freehire#4124).
//
// Add an entry when an adapter fix changes what its detail yields, sizing each day's slice
// to fit the provider's detail budget alongside new postings. The write
// stamps hydrated_at past the date, so a posting read once leaves the re-read whether or not the
// source states the field. An entry past three passes does nothing and can be deleted. A
// fix to what the LISTING yields is not repaired this way; that remains INGEST_REFETCH_ALL's job.
var detailFieldAdded = map[string]struct {
	added  time.Time
	slices int64
}{
	"ess":      {deadlineReadLive, detailRereadSlices},
	"mojposao": {deadlineReadLive, detailRereadSlices},
	"nsz":      {deadlineReadLive, detailRereadSlices},
	"optius":   {deadlineReadLive, detailRereadSlices},
	// The board in #5857 lists about 8,000 postings. At 125 per day on average,
	// new pages still have room under the 200-page cap per board and run.
	"sitemapldjson": {time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC), 64},
	// 14,700 of its 15,200 open postings had no place. A third is about two hours of its shared
	// pace, spread over the day's runs; one left unread is still refreshed (DeferIdentities).
	"avature": {time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC), 3},
	// An ad published as a picture was stored with a body of bare markup. A quarter of the 2,170
	// open postings and a weekday's 230 new ones fit the 1,000 posting pages of a run.
	"infostud": {time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC), 4},
}

// detailRereadSlices spreads a detailFieldAdded re-read over a week. The slice is what keeps the
// re-read from closing live postings: a withheld row is offered as new, and one an adapter leaves
// unread past its maxNewPerRun gets no liveness refresh that run, so the backlog of a run must fit
// the bound. Open postings against the bound, measured 2026-11-04: ess 4,212 / 1,200, infostud
// 3,762 / 1,000, mojposao 2,348 / 1,200, optius 1,342 / 400, nsz 590 / 1,200. A seventh of each
// fits, and a row outside today's slice is refreshed as usual.
const detailRereadSlices = 7

// WithDetailReread stops after three passes so a detail that keeps failing does not come
// back forever. A provider with BODY_REFRESH_DAYS set keeps the operator's own cadence.
func (b BodyRefresh) WithDetailReread(provider string, now time.Time) BodyRefresh {
	field, ok := detailFieldAdded[provider]
	if !ok || b.Enabled() || now.Before(field.added) {
		return b
	}
	// Counted from the entry's own day, not the day of the year: that restarts on January 1 and
	// would give some slices only two of the three passes.
	day := int64(now.Sub(field.added) / (24 * time.Hour))
	if day >= 3*field.slices {
		return b
	}
	return BodyRefresh{
		Cutoff: field.added,
		Slices: field.slices,
		Slot:   day % field.slices,
	}
}

// expiredRereadSlices gives each posting one day of the week.
const expiredRereadSlices = 7

// ExpiredReread re-reads the postings a source still lists although their stored deadline passed
// longer than pipeline.DeadlineRecheckWindow ago. An employer republishes a vacancy under its old
// id weeks after the deadline and only the detail states the new date, so without the re-read the
// posting stays closed for as long as the source shows it. A source may also just go on listing
// expired postings (EURES), hence one UTC day a week, until read that day. A page that yields no
// posting leaves no stamp and is asked for on every crawl of that day. A quiet board is crawled
// every few days (pipeline.QuietFor) and can miss a posting's day, so there it may take weeks.
func ExpiredReread(now time.Time) BodyRefresh {
	const day = 24 * time.Hour
	midnight := now.Truncate(day) // UTC: Truncate counts from the zero time
	return BodyRefresh{
		Cutoff: midnight,
		Slices: expiredRereadSlices,
		Slot:   midnight.Unix() / int64(day/time.Second) % expiredRereadSlices,
	}
}

// sliceOfDay is the slice a run takes: the one named by the day of the year.
func sliceOfDay(now time.Time, slices int64) int64 {
	return int64(now.YearDay()) % slices
}

// LinkedInBodyRefreshDays is LinkedIn's built-in re-read window. Every other provider ships with
// the refresh disabled, but a stored LinkedIn posting that stays listed is otherwise only ever
// touched: the touch keeps last_seen_at fresh, so liveness never probes it and a posting closed
// on LinkedIn would stay open for good. Re-reading it is what notices the closed notice.
const LinkedInBodyRefreshDays = 3

// WithProviderDefault gives a provider that cannot ship without a re-read window its default
// when the operator configured none. An explicit BODY_REFRESH_DAYS (already resolved into b)
// always wins, and slice 1 makes every stored row older than the window eligible.
func (b BodyRefresh) WithProviderDefault(provider string, now time.Time) BodyRefresh {
	if b.Enabled() || provider != "linkedin" {
		return b
	}
	return BodyRefresh{Cutoff: now.AddDate(0, 0, -LinkedInBodyRefreshDays), Slices: 1, Slot: sliceOfDay(now, 1)}
}
