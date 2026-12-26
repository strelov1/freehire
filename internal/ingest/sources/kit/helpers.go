package kit

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/strelov1/freehire/internal/dict/location"
)

// DefaultDetailWorkers bounds the per-board detail-fetch fan-out for adapters whose
// list endpoint omits the description. All detail adapters share this default; an
// adapter needing a different bound reintroduces its own const at that call site.
const DefaultDetailWorkers = 8

// FetchDetails maps each posting to a Job via fetch, running fetch concurrently with a
// bounded worker pool of the given size. A posting whose fetch returns ok=false is
// dropped, so one failed detail request never aborts the board. The surviving jobs keep
// their postings' relative order. Adapters whose list endpoint omits the description
// (SmartRecruiters, Rippling, BambooHR) share this so the bound and isolation behave
// identically across platforms.
//
// An adapter whose detail request is a posting's ONLY source must not spend that drop on a
// request it merely could not READ: it returns UnreadableDetail(...) with ok=true instead, so
// the pipeline can tell a posting that is gone from one this crawl failed to see.
func FetchDetails[P any](postings []P, workers int, fetch func(P) (Job, bool)) []Job {
	jobs := make([]*Job, len(postings))
	sem := make(chan struct{}, workers)
	var wg sync.WaitGroup
	for i, p := range postings {
		wg.Add(1)
		sem <- struct{}{}
		go func(i int, p P) {
			defer wg.Done()
			defer func() { <-sem }()
			if j, ok := fetch(p); ok {
				jobs[i] = &j
			}
		}(i, p)
	}
	wg.Wait()

	out := make([]Job, 0, len(jobs))
	for _, j := range jobs {
		if j != nil { // nil = detail fetch failed, skipped
			out = append(out, *j)
		}
	}
	return out
}

// HydrationLanes picks one run's detail requests out of a hydrating aggregator's unseen
// postings, which arrive newest first: the newest fresh, then backlog postings from the rest,
// starting at an offset that advances by backlog every hour and wraps around.
//
// The backlog lane exists for the postings the pipeline discards unsaved — an employer already
// covered by a non-aggregator source, a hidden employer — when the listing cannot name the
// employer before the page is bought (no DetailGate to consult). Such a posting is never stored,
// so it stays unseen and is bought again on every run; newest-first alone would stall the
// backlog for good once those outnumbered the budget. The moving window always reaches older
// postings; what it re-reads in passing is the cost of not keeping a record of declined ids,
// which nothing in the pipeline does.
func HydrationLanes[P any](unseen []P, fresh, backlog int, now time.Time) []P {
	picked, _ := splitLanes(unseen, fresh, backlog, now)
	return picked
}

// splitLanes is HydrationLanes together with the postings it leaves for a later run.
func splitLanes[P any](unseen []P, fresh, backlog int, now time.Time) (picked, left []P) {
	if len(unseen) <= fresh+backlog {
		return unseen, nil
	}
	rest := unseen[fresh:]
	start := int((now.Unix() / 3600 * int64(backlog)) % int64(len(rest)))
	turned := slices.Concat(rest[start:], rest[:start])
	return slices.Concat(unseen[:fresh], turned[:backlog]), turned[backlog:]
}

// Hydration is what one bounded, per-posting-detail aggregator tells the shared walk about
// itself: its log prefix, how its logs name a page (noun "posting", plural "postings", unit
// "posting pages" in the none-answered failure), the per-run page budget and fan-out, and the
// margin it leaves the run's deadline for the pipeline's own writes.
type Hydration struct {
	Provider     string
	Noun         string
	Plural       string
	Unit         string
	MaxNewPerRun int
	Workers      int
	Deadline     time.Duration
	// Backlog is how much of MaxNewPerRun goes to the moving window of HydrationLanes; the rest,
	// by default all of it, goes to the head of the unseen postings. Now is the clock that moves
	// the window, the wall clock when zero.
	Backlog int
	Now     time.Time
	// MarkUnreadable yields an UnreadableDetail marker for a posting whose detail failed, unless
	// DeferIdentities names it. Without either the posting is dropped until a later run reads it.
	MarkUnreadable bool
	// DeferIdentities yields a DeferredDetail marker for every listed posting left unread —
	// past the budget, out of time, or a failed detail — after the ones it read. A fullCatalog
	// adapter sets it so a posting the run did not read still refreshes its stored row by identity
	// (and does not withhold the source-scoped close); the listing must name each posting by the
	// identity a detail read would store.
	DeferIdentities bool
}

// NearDeadline reports that the run is inside the margin a hydrating adapter leaves to the
// pipeline's own writes. A zero margin leaves everything to the run and stops nothing early.
// Adapters that keep their own walk (see AGENT-REFERENCE.md, "A crawl that reads nothing of
// what it listed must fail") call it instead of carrying a copy of the comparison.
func NearDeadline(ctx context.Context, margin time.Duration) bool {
	if margin == 0 {
		return false
	}
	d, ok := ctx.Deadline()
	return ok && time.Until(d) < margin
}

func (h Hydration) nearDeadline(ctx context.Context) bool { return NearDeadline(ctx, h.Deadline) }

// HydrateNew is the walk every such adapter shares: list, refresh the postings the catalogue
// already holds, yield body-less the ones the coverage gate condemns, and read up to
// MaxNewPerRun of the rest through FetchDetails. It fails when it asked for at least one page
// and none answered (see AGENT-REFERENCE.md, "A crawl that reads nothing of what it listed must
// fail"); a page left unread for want of time or of budget is logged and deferred to a later
// run, never counted as a failure.
//
// The budget is taken from the head of the unseen postings, in the listing's order or, when order
// is given, in the one it puts them into. Backlog spends a part of it on the window of
// HydrationLanes instead.
//
// base builds a posting's body-less Job; its Company is both the key the gate is asked about and
// the key a covered posting is recognised by. A posting with none is never condemned, so an
// adapter whose listing names no employer (turijobs, hzz) passes a zero DetailGate. label is the
// posting's id as its adapter logs it (an int or a string), printed with %v.
func HydrateNew[P any](ctx context.Context, h Hydration, postings []P, seen func(externalID string) bool, gate DetailGate, order func([]P), base func(P) Job, label func(P) any, detail func(context.Context, P) (Job, bool, error)) ([]Job, error) {
	var covered map[string]bool
	if gate.Covered != nil {
		companies := make([]string, 0, len(postings))
		for _, p := range postings {
			if company := base(p).Company; company != "" {
				companies = append(companies, company)
			}
		}
		covered = gate.Covered(companies)
	}

	// left is what this run does not read, held only when DeferIdentities has to name it. The
	// detail workers add to it side by side.
	var mu sync.Mutex
	var left []P
	leave := func(ps ...P) {
		if h.DeferIdentities {
			mu.Lock()
			defer mu.Unlock()
			left = append(left, ps...)
		}
	}
	// An order of the adapter's own and a backlog lane both pick from every unseen posting;
	// without either the listing's order stands and the loop never holds more than the budget.
	pickLater := order != nil || h.Backlog > 0
	var kept []Job
	var unseen []P
	deferred := 0
	for _, p := range postings {
		b := base(p)
		switch {
		case seen(b.ExternalID):
			b.SeenRefresh = true
			kept = append(kept, b)
		case covered[b.Company]:
			kept = append(kept, b)
		case pickLater || len(unseen) < h.MaxNewPerRun:
			unseen = append(unseen, p)
		default:
			deferred++
			leave(p)
		}
	}
	if order != nil {
		order(unseen)
	}
	backlog := min(h.Backlog, h.MaxNewPerRun)
	picked, past := splitLanes(unseen, h.MaxNewPerRun-backlog, backlog, cmp.Or(h.Now, time.Now()))
	deferred += len(past)
	leave(past...)

	var answered, outOfTime atomic.Int64
	read := FetchDetails(picked, h.Workers, func(p P) (Job, bool) {
		if h.nearDeadline(ctx) {
			outOfTime.Add(1)
			leave(p)
			return Job{}, false
		}
		job, ok, err := detail(ctx, p)
		if err != nil {
			log.Printf("%s: %s %v failed; deferring: %v", h.Provider, h.Noun, label(p), err)
			leave(p)
			b := base(p)
			return UnreadableDetail(b.ExternalID, b.URL, b.Company), h.MarkUnreadable && !h.DeferIdentities
		}
		answered.Add(1)
		return job, ok
	})
	// A crawl that read no page at all is broken, not quiet. "Answered" counts a posting the
	// site reported gone; postings left for want of time are not failures.
	if asked := int64(len(picked)) - outOfTime.Load(); asked > 0 && answered.Load() == 0 {
		return nil, fmt.Errorf("%s: requested %d %s and none answered", h.Provider, asked, h.Unit)
	}
	if n := outOfTime.Load(); n > 0 {
		log.Printf("%s: %d new %s left unread as the run neared its deadline, deferred to later runs", h.Provider, n, h.Plural)
	}
	if deferred > 0 {
		log.Printf("%s: %d new %s past this run's bound of %d, deferred to later runs", h.Provider, deferred, h.Plural, h.MaxNewPerRun)
	}
	kept = append(slices.Grow(kept, len(read)+len(left)), read...)
	for _, p := range left {
		b := base(p)
		kept = append(kept, DeferredDetail(b.ExternalID, b.URL, b.Company))
	}
	return kept, nil
}

// FetchDetailsStream maps each posting to a Job via fetch, concurrently with a bounded worker
// pool, emitting each successful Job to emit as soon as its detail completes (a posting whose
// fetch returns ok=false is dropped). Unlike FetchDetails it does not buffer or preserve order,
// so a streaming adapter persists postings incrementally. emit is called from worker goroutines
// — the caller must make it concurrency-safe. It blocks until every posting has been attempted.
func FetchDetailsStream[P any](postings []P, workers int, fetch func(P) (Job, bool), emit func(Job)) {
	sem := make(chan struct{}, workers)
	var wg sync.WaitGroup
	for _, p := range postings {
		wg.Add(1)
		sem <- struct{}{}
		go func(p P) {
			defer wg.Done()
			defer func() { <-sem }()
			if j, ok := fetch(p); ok {
				emit(j)
			}
		}(p)
	}
	wg.Wait()
}

// DetailUnreadable reports whether a failed detail request left the crawl WITHOUT information
// about the posting, rather than telling it something. A 404 or a 410 is the platform's own
// answer that the posting no longer exists — evidence, on which not seeing it again is the
// right reading. Anything else (a timeout, a refusal, a 5xx, an undecodable body) says only
// that this request failed, and a crawl that files it as an absence closes a live posting once
// the sweep's grace window elapses.
//
// It classifies what SURVIVED the shared client's own retries — 429, 5xx and network errors
// are retried before an error ever reaches an adapter — and matches the status structurally
// through *StatusError, the same way IsRateLimited does rather than scraping the message.
func DetailUnreadable(err error) bool {
	var se *StatusError
	if !errors.As(err, &se) {
		return true // a transport or decode failure states nothing about the posting
	}
	return se.Code != http.StatusNotFound && se.Code != http.StatusGone
}

// IsGone reports whether a failed request is the platform's own answer that the page no
// longer exists (404 or 410) — the one failure DetailUnreadable does not count as unreadable.
// An adapter's detail read answers it by yielding the posting as gone, not as an error.
func IsGone(err error) bool {
	var se *StatusError
	return errors.As(err, &se) && (se.Code == http.StatusNotFound || se.Code == http.StatusGone)
}

// ErrNoPosting marks a page that answered without a JobPosting. It is never the platform's
// answer that the posting is gone — a taken-down posting answers 404 or 410 (IsGone) — and
// counts as no answer rather than a removal, so the posting is deferred, never closed.
var ErrNoPosting = errors.New("page carries no JobPosting")

// UnreadableDetail is the marker a link-only adapter yields in place of a posting whose detail
// it could not read (see Job.Unreadable). It carries the identity the adapter holds without the
// detail; company is what lets the pipeline name the employer whose close scope this run may
// not license, and is the board's configured employer when nothing better is known.
//
// Two cases deliberately stay a plain drop rather than becoming a marker. A link carrying no
// posting id at all is not a posting this catalogue could ever have stored, so no close can
// reach it. And a page the platform answers 404/410 for is gone, which is the whole point of
// the distinction. Everything in between — including a 200 that carries no posting — is a
// marker: the one cause that would explain an empty page across a WHOLE board is the platform
// changing its markup, and reading that as "every posting is gone" is the mass-close this
// exists to prevent.
func UnreadableDetail(externalID, url, company string) Job {
	return Job{Unreadable: true, ExternalID: externalID, URL: url, Company: company}
}

// DeferredDetail is UnreadableDetail for a posting the adapter leaves for a later run when its
// listing names the posting by the identity a read would store (see Job.Deferred).
func DeferredDetail(externalID, url, company string) Job {
	j := UnreadableDetail(externalID, url, company)
	j.Deferred = true
	return j
}

// IsRemote infers a job's remote flag from its location text. Adapters share it so
// the heuristic stays consistent across platforms. It matches the English "remote" and
// the Russian "удал…" (удалённо/удалённая/удалёнка) so RU-segment boards flag correctly.
func IsRemote(location string) bool {
	l := strings.ToLower(location)
	return strings.Contains(l, "remote") || strings.Contains(l, "удал")
}

// WorkModeFromRemote maps an adapter's STRUCTURED remote flag to a work mode:
// "remote" when set, else "" (a false flag does not imply onsite vs hybrid, so it
// is left unknown for the parser/LLM to resolve). Adapters whose API exposes a remote
// boolean and nothing better (Workable, Breezy) use this. Reach for it only after
// checking that the API carries no richer field: an ATS that also reports hybrid needs
// WorkModeFromRemoteHybrid, and one with a workplace-type enum needs WorkplaceTypeMode —
// a lone boolean often means "not onsite", which is not the same as "remote".
func WorkModeFromRemote(remote bool) string {
	if remote {
		return "remote"
	}
	return ""
}

// WorkModeFromRemoteHybrid maps the PAIR of booleans an ATS exposes when it tracks remote
// and hybrid separately (Recruitee, SmartRecruiters) to a work mode. Reading the remote one
// alone silently drops every hybrid posting, which is most of them on some boards.
//
// Remote wins when a posting sets both (Recruitee renders each as "Remote job"), so the
// broader arrangement is what the employer means. Both false stays "" rather than "onsite": an
// ATS cannot distinguish "marked as office" from "not marked at all", and the dictionary
// contract forbids the guess.
func WorkModeFromRemoteHybrid(remote, hybrid bool) string {
	switch {
	case remote:
		return "remote"
	case hybrid:
		return "hybrid"
	default:
		return ""
	}
}

// WorkplaceTypeMode maps an ATS workplace-type enum (as Lever and JustJoin expose) to our
// work mode vocabulary; an unspecified/unknown value yields "".
func WorkplaceTypeMode(t string) string {
	switch strings.ToLower(strings.TrimSpace(t)) {
	case "remote":
		return "remote"
	case "hybrid":
		return "hybrid"
	case "on-site", "onsite", "on site", "on_site", "office":
		return "onsite"
	default:
		return ""
	}
}

// CountryFromCode normalizes an ATS-supplied country code (Lever/Workday alpha-2, Ashby
// alpha-3) into the []string Job.Countries expects, via location.NormalizeCountry.
// Returns nil for an empty or unresolved code — never a one-element slice holding "" —
// so an adapter can wire it straight into Job.Countries without an extra empty check.
func CountryFromCode(code string) []string {
	c := location.NormalizeCountry(code)
	if c == "" {
		return nil
	}
	return []string{c}
}

// CountriesFromCodes is the multi-place counterpart of CountryFromCode: it normalizes a
// posting's whole set of ATS-supplied country codes, dropping unresolved and duplicate ones and
// keeping first-seen order. A posting listed across several places states several countries,
// and keeping only the first would hide it from a filter on any of the others. Returns nil
// when nothing resolves, so an adapter can wire it straight into Job.Countries.
func CountriesFromCodes(codes []string) []string {
	var out []string
	seen := make(map[string]struct{}, len(codes))
	for _, code := range codes {
		c := location.NormalizeCountry(code)
		if c == "" {
			continue
		}
		if _, dup := seen[c]; dup {
			continue
		}
		seen[c] = struct{}{}
		out = append(out, c)
	}
	return out
}

// DistinctJoin maps each item to a label, drops blank and duplicate labels (keeping first-seen
// order), and joins the rest with sep. Adapters that build a location from a list of place
// objects share it (getmatch, habrcareer) instead of each re-looping.
func DistinctJoin[T any](items []T, sep string, label func(T) string) string {
	var kept []string
	seen := map[string]struct{}{}
	for _, it := range items {
		l := strings.TrimSpace(label(it))
		if l == "" {
			continue
		}
		if _, ok := seen[l]; ok {
			continue
		}
		seen[l] = struct{}{}
		kept = append(kept, l)
	}
	return strings.Join(kept, sep)
}

// TrimURLSuffix drops any query string or fragment from a URL, leaving just the path. Adapters
// that extract an id from the end of a URL path use it so a tracking suffix (?utm=…) or a #anchor
// does not defeat an end-anchored id pattern.
func TrimURLSuffix(u string) string {
	if i := strings.IndexAny(u, "?#"); i >= 0 {
		return u[:i]
	}
	return u
}

// FirstSubmatch returns the first capture group of pattern in s, or "". Adapters that pull a
// native posting id out of a URL with a single-group regex funnel through it, so the "match,
// else empty" idiom is written once. It takes the method rather than *regexp.Regexp, so a
// caller on the standard library's regexp (cmd/harvest-boards) can pass one of its own.
func FirstSubmatch(pattern interface{ FindStringSubmatch(string) []string }, s string) string {
	if m := pattern.FindStringSubmatch(s); m != nil {
		return m[1]
	}
	return ""
}

// JoinNonEmpty joins the non-empty parts with ", ", so a location built from
// separate city/state/country fields skips blanks.
func JoinNonEmpty(parts ...string) string {
	var kept []string
	for _, p := range parts {
		if strings.TrimSpace(p) != "" {
			kept = append(kept, p)
		}
	}
	return strings.Join(kept, ", ")
}

// FirstNonEmpty returns the first part that is not the empty string, or "" when every part is
// empty. Adapters use it for the "this value, else fall back to that one" choice. The check is
// exact-empty (not whitespace-trimmed), unlike JoinNonEmpty.
func FirstNonEmpty(parts ...string) string {
	for _, p := range parts {
		if p != "" {
			return p
		}
	}
	return ""
}

// retryDelayCap bounds the exponential backoff RetryWhile applies. Past half a minute the
// wait is no longer riding out a burst, it is holding a board's whole crawl open.
const retryDelayCap = 30 * time.Second

// RetryWhile runs call, retrying while retry says the error is worth another attempt and
// giving up after maxAttempts retries (so at most maxAttempts+1 calls). The wait starts at
// base and doubles up to retryDelayCap; a cancelled context ends the wait and the walk.
//
// The predicate is the caller's, not this function's: what a status code MEANS is the
// adapter's judgement (http.go's shared client deliberately leaves status branching to
// them), and the two adapters that share this loop happen to have reached the same one.
// The attempt count and the base delay stay at each adapter's own call site, where its own
// measurement of the platform's cap is written down.
func RetryWhile(ctx context.Context, maxAttempts int, base time.Duration, retry func(error) bool, call func() error) error {
	delay := base
	var err error
	for attempt := 0; attempt <= maxAttempts; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(delay):
			}
			if delay < retryDelayCap {
				delay *= 2
			}
		}
		if err = call(); err == nil || !retry(err) {
			return err
		}
	}
	return err
}

// IsRateLimited reports whether err is a rate-limit response (HTTP 403 or 429). The shared
// client surfaces a non-2xx response as a typed *StatusError, so the status code is matched
// structurally (errors.As) rather than scraped from the message.
//
// 403 is in here because Eightfold and some Workday tenants return 403 for a burst rather than
// 429. The shared client already retries 429/5xx/network on its own; this is what the two
// adapters add on top.
func IsRateLimited(err error) bool {
	var se *StatusError
	return errors.As(err, &se) && (se.Code == 403 || se.Code == 429)
}

// IsRefused reports an answer worth asking again: a refusal (403), a rate limit (429) or a server
// failure (5xx). A request no answer arrived for is not one; IsRefusedOrTransient counts it too.
func IsRefused(err error) bool {
	var se *StatusError
	return errors.As(err, &se) && (se.Code == 403 || se.Code == 429 || se.Code >= 500)
}

// IsRefusedOrTransient reports whether a request is worth repeating: the platform refused it
// (403/429), answered with a server error (5xx), or no answer arrived at all — a timeout, a
// reset, a body cut short. A 4xx answer is the platform's verdict and is not repeated. It is for
// a crawl where one lost request costs the whole run (a listing that must be read whole), so a
// slow proxy exit or a passing 500 must not end it; a cancelled run is never retried, since
// RetryWhile stops on the context.
func IsRefusedOrTransient(err error) bool {
	var se *StatusError
	if !errors.As(err, &se) {
		return !errors.Is(err, context.Canceled)
	}
	return IsRefused(err)
}

// PascalEmploymentType maps an enum spelled "FullTime" (Ashby, Speedrun) onto the freehire
// vocabulary, returning "" for an unknown/absent value so the description parser decides.
func PascalEmploymentType(t string) string {
	switch t {
	case "FullTime":
		return "full_time"
	case "PartTime":
		return "part_time"
	case "Contract", "Temporary":
		return "contract"
	case "Intern", "Internship":
		return "internship"
	default:
		return ""
	}
}

// ListedJobs maps every listed posting and keeps the ones toJob accepts, for a listing that already
// states all a Job needs.
func ListedJobs[P any](postings []P, toJob func(P) (Job, bool)) []Job {
	jobs := make([]Job, 0, len(postings))
	for _, p := range postings {
		if job, ok := toJob(p); ok {
			jobs = append(jobs, job)
		}
	}
	return jobs
}

// HeadedSection renders one body section under its heading, or "" when it is empty.
func HeadedSection(heading, body string) string {
	if strings.TrimSpace(body) == "" {
		return ""
	}
	return "<h3>" + heading + "</h3>" + body
}

// CollapseSpace trims s and folds every whitespace run into a single space.
func CollapseSpace(s string) string { return strings.Join(strings.Fields(s), " ") }
