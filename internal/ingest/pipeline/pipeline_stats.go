package pipeline

// Stats reports what a run did: Ingested counts saved jobs, Failed counts boards that
// errored (unknown provider or a fetch failure), Skipped counts jobs that fetched fine
// but failed to persist, and Cooled counts boards skipped because they are in cooldown (a
// deliberate back-off, distinct from a failure). Skipped is surfaced so a run whose
// every save fails (e.g. a DB schema drift) is not mistaken for a clean success.
type Stats struct {
	Ingested int
	Failed   int
	Skipped  int
	Cooled   int
	// Quiet counts boards skipped because their listing kept coming back unchanged (QuietFor) —
	// kept apart from Cooled, which means a FAILING board.
	Quiet      int
	Discovered int // non-native LinkedIn postings handed to ATS discovery, never stored as LinkedIn
	// Refreshed counts the stored open rows among unreadable postings whose liveness the
	// run refreshed (CoveredRefresher). Not Ingested — no content was written — but evidence the
	// crawl worked all the same, so the normal stale-job sweep can account for listed identities.
	Refreshed int
	// RefreshFailed counts unreadable postings whose refresh failed. The listing named them,
	// but their stored rows keep the last_seen_at they had, so the board's close scopes are
	// withheld (boardQualifies, cmd/ingest's sweepBySource): reading that age as absence would
	// close a posting still listed.
	RefreshFailed int
	// Unreadable counts postings the board's listing NAMED but whose detail this crawl could
	// not read (sources.Job.Unreadable). It is deliberately not Failed: the board answered, so
	// failing it would cool a working board and freeze its whole catalogue over a per-posting
	// hole. What it does instead is withhold this run's close scopes for the board — an
	// unreadable posting is missing from the crawl's evidence, and the sweep must not read a
	// posting it could not see as a posting that is gone. See boardReadWhatItListed.
	Unreadable int
	// Deferred counts the listed postings an adapter left for a later run under the identity a
	// read would store (sources.Job.Deferred): past its detail budget, or a read that failed.
	// Their stored rows are refreshed as Unreadable's are, but their listing accounts for them,
	// so they withhold no close scope. They still leave work pending, so the board is not quiet.
	Deferred int
	// Interrupted counts boards whose crawl was still under way when the run's context ended —
	// the crawl deadline cmd/ingest sets ahead of its unit's timeout, or a signal. Such a board
	// stopped at an arbitrary point: its fetch, or the writes that refresh last_seen_at, reached
	// only part of it, so it must never prove coverage (boardQualifies). It is not Failed: the
	// board did nothing wrong, the run simply ran out of time around it.
	Interrupted int
	// RecentUnsupported counts boards a recent-only run skipped because their adapter has no
	// date filter (sources.RecentSource). Reported so the run says what it left alone rather
	// than doing a hidden full crawl.
	RecentUnsupported int
	// SeenUnknown counts boards a hydrating adapter crawled without the catalogue's seen-set,
	// because the lookup failed. Every stored posting then reads as new, so a budgeted adapter
	// yields only its budget of them and refreshes none of the rest: the crawl is no evidence
	// of what is gone, and the board's close scopes are withheld (boardQualifies, the company
	// scope through UnprovenCompanies, cmd/ingest's source scope).
	SeenUnknown int
	// QualifyingBoards lists, per provider once merged into RunStats, the boards this run
	// structurally PROVED it covered — see boardQualifies. It is the post-run sweep's board
	// scope input (freehire#2328): cmd/ingest still gates a board-scoped close on the
	// provider's adapter carrying the fullBoardListing marker before using any of these.
	QualifyingBoards []BoardRef
	// EmptyBoards lists the boards this run crawled to completion whose listing named no
	// posting at all — see boardListedEmpty. cmd/ingest adds them to the board scope only for a
	// provider whose adapter is registered as proving an empty answer (emptyBoardListing on top
	// of fullBoardListing); for every other provider an empty answer may be a broken crawl.
	EmptyBoards []BoardRef
	// UnprovenCompanies lists the company slugs whose postings this run may NOT be used as
	// evidence to close, because a board they are filed under did not read what it listed
	// (boardReadWhatItListed). cmd/ingest subtracts them from the crawled-company scope of
	// CloseUnseenJobs; the run still records everything it did manage to read, so the fix
	// costs latency on a genuine removal and never a live posting.
	//
	// Carried per company rather than per board because the company scope is what the sweep
	// speaks: a board's whole company set is withheld, not just the employers of the postings
	// that failed, since a board that could not read part of itself has proved nothing about
	// any of the employers on it.
	UnprovenCompanies []string
	// SkippedBoards is the name of every board whose rows this run did not look at: skipped in
	// quiet pause or failure cooldown, failed to fetch, or never given to the run (another
	// shard's, or filtered out), which cmd/ingest adds with RunStats.SkipBoards. The company- and
	// source-scoped unseen closes exclude them (externalid.SplitBoards says how their rows are
	// matched): such a board's rows' age since last seen says nothing about them, a quiet pause
	// lasts longer than the sweep's 48h window, and a failed board's company can still reach the
	// company scope through another board the run crawled.
	SkippedBoards []string
}

// add accumulates another Stats into s, so the per-board and per-provider merges cannot
// drift apart when a counter is added.
func (s *Stats) add(o Stats) {
	s.Ingested += o.Ingested
	s.Failed += o.Failed
	s.Skipped += o.Skipped
	s.Cooled += o.Cooled
	s.Quiet += o.Quiet
	s.Discovered += o.Discovered
	s.Refreshed += o.Refreshed
	s.RefreshFailed += o.RefreshFailed
	s.Unreadable += o.Unreadable
	s.Deferred += o.Deferred
	s.Interrupted += o.Interrupted
	s.SeenUnknown += o.SeenUnknown
	s.RecentUnsupported += o.RecentUnsupported
	s.QualifyingBoards = append(s.QualifyingBoards, o.QualifyingBoards...)
	s.EmptyBoards = append(s.EmptyBoards, o.EmptyBoards...)
	s.UnprovenCompanies = append(s.UnprovenCompanies, o.UnprovenCompanies...)
	s.SkippedBoards = append(s.SkippedBoards, o.SkippedBoards...)
}

// RunStats is a run's outcome broken down by provider. A run may cover several providers
// (a mixed board file), and the post-run unseen-job sweep is per provider, so the breakdown
// is kept rather than a single aggregate; Total folds it back when only the sum is needed.
type RunStats map[string]Stats

// SkipBoards adds boards to every provider's SkippedBoards: the boards the run was never given
// (OutOfScopeBoards), which the sweep leaves alone as it leaves the ones the run skipped.
func (rs RunStats) SkipBoards(boards []string) {
	for provider, s := range rs {
		s.SkippedBoards = append(s.SkippedBoards, boards...)
		rs[provider] = s
	}
}

// Launched makes sure provider has an entry. A run stopped before it admitted a board has none, yet
// the sweep's close by age (closePastMaxUnseen in cmd/ingest) must still see that it ran.
func (rs RunStats) Launched(provider string) {
	if _, ok := rs[provider]; !ok {
		rs[provider] = Stats{}
	}
}

// Total sums the per-provider stats into one aggregate (for the run's done-log line).
func (rs RunStats) Total() Stats {
	var t Stats
	for _, s := range rs {
		t.add(s)
	}
	return t
}
