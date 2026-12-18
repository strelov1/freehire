package sources

import (
	"context"
	"time"

	"golang.org/x/net/html"

	"github.com/strelov1/freehire/internal/ingest/sources/kit"
	"github.com/strelov1/freehire/internal/platform/json"
)

// The adapter kernel moved to sources/kit (#4586), then the DOM walk and the schema.org
// JobPosting decoder. These names keep this package's API and the adapters still in it
// compiling unchanged while the families move out one at a time.
// shortcut: one alias per kernel name; delete each when nothing in sources uses it, and the file
// with the last adapter.

type (
	Job                = kit.Job
	BodyTooLargeError  = kit.BodyTooLargeError
	StatusError        = kit.StatusError
	ChallengeError     = kit.ChallengeError
	JSONGetter         = kit.JSONGetter
	JSONResolvedGetter = kit.JSONResolvedGetter
	StreamGetter       = kit.StreamGetter
	XMLGetter          = kit.XMLGetter
	XMLResolvedGetter  = kit.XMLResolvedGetter
	HTMLGetter         = kit.HTMLGetter
	HTMLResolvedGetter = kit.HTMLResolvedGetter
	TextGetter         = kit.TextGetter
	HeaderTextGetter   = kit.HeaderTextGetter
	LargeTextGetter    = kit.LargeTextGetter
	JSONPoster         = kit.JSONPoster
	HeaderJSONGetter   = kit.HeaderJSONGetter
	HeaderJSONPoster   = kit.HeaderJSONPoster
	CookieReader       = kit.CookieReader
	HeaderFormPoster   = kit.HeaderFormPoster
	FormJSONPoster     = kit.FormJSONPoster
	FormTextPoster     = kit.FormTextPoster
	HTTPClient         = kit.HTTPClient
	CompanyEntry       = kit.CompanyEntry
	ApplicationMethod  = kit.ApplicationMethod
	Source             = kit.Source
	StreamingSource    = kit.StreamingSource
	HydratingSource    = kit.HydratingSource
	RecentSource       = kit.RecentSource
	CoverageGated      = kit.CoverageGated
	DetailGate         = kit.DetailGate
	CompanyDescriber   = kit.CompanyDescriber
	RegionScopedBoards = kit.RegionScopedBoards
)

const (
	DefaultSweepGrace    = kit.DefaultSweepGrace
	ApplyOnSite          = kit.ApplyOnSite
	ApplyExternal        = kit.ApplyExternal
	defaultDetailWorkers = kit.DefaultDetailWorkers
)

func NotFuture(t *time.Time) *time.Time      { return kit.NotFuture(t) }
func ParseDate(s string) *time.Time          { return kit.ParseDate(s) }
func ParseEpochMillis(ms int64) *time.Time   { return kit.ParseEpochMillis(ms) }
func ParseRFC3339(s string) *time.Time       { return kit.ParseRFC3339(s) }
func IsRemote(location string) bool          { return kit.IsRemote(location) }
func UnescapeEncodedHTML(s string) string    { return kit.UnescapeEncodedHTML(s) }
func LenientPercentUnescape(s string) string { return kit.LenientPercentUnescape(s) }

// ErrBoardGone is the shared sentinel for a platform that explicitly says a board is gone.
var ErrBoardGone = kit.ErrBoardGone

var (
	parseRFC3339             = kit.ParseRFC3339
	parseDate                = kit.ParseDate
	parseLayout              = kit.ParseLayout
	parseEpochMillis         = kit.ParseEpochMillis
	parseEpochSeconds        = kit.ParseEpochSeconds
	parsePubDate             = kit.ParsePubDate
	parseRFC3339OrDate       = kit.ParseRFC3339OrDate
	parseSpaceTime           = kit.ParseSpaceTime
	collapseSpace            = kit.CollapseSpace
	countriesFromCodes       = kit.CountriesFromCodes
	countryFromCode          = kit.CountryFromCode
	isGone                   = kit.IsGone
	nearDeadline             = kit.NearDeadline
	errNoPosting             = kit.ErrNoPosting
	detailUnreadable         = kit.DetailUnreadable
	firstNonEmpty            = kit.FirstNonEmpty
	firstSubmatch            = kit.FirstSubmatch
	headedSection            = kit.HeadedSection
	walk                     = kit.Walk
	Attr                     = kit.Attr
	textContent              = kit.TextContent
	ldJobPosting             = kit.LDJobPosting
	jobPostingNode           = kit.JobPostingNode
	isRateLimited            = kit.IsRateLimited
	isRefusedOrTransient     = kit.IsRefusedOrTransient
	isRemote                 = kit.IsRemote
	joinNonEmpty             = kit.JoinNonEmpty
	retryWhile               = kit.RetryWhile
	trimURLSuffix            = kit.TrimURLSuffix
	unreadableDetail         = kit.UnreadableDetail
	deferredDetail           = kit.DeferredDetail
	workModeFromRemote       = kit.WorkModeFromRemote
	workModeFromRemoteHybrid = kit.WorkModeFromRemoteHybrid
	workplaceTypeMode        = kit.WorkplaceTypeMode
	isSalaryPeriod           = kit.IsSalaryPeriod
	roundSalaryPart          = kit.RoundSalaryPart
	rubMonthlySalary         = kit.RubMonthlySalary
	encodedTagOpener         = kit.EncodedTagOpener
	liveTagOpener            = kit.LiveTagOpener
	sanitizeHTML             = kit.SanitizeHTML
	unescapeEncodedHTML      = kit.UnescapeEncodedHTML
	errListingAbsent         = kit.ErrListingAbsent
)

func fetchDetails[P any](postings []P, workers int, fetch func(P) (Job, bool)) []Job {
	return kit.FetchDetails(postings, workers, fetch)
}
func hydrationLanes[P any](unseen []P, fresh, backlog int, now time.Time) []P {
	return kit.HydrationLanes(unseen, fresh, backlog, now)
}
func hydrateNew[P any](ctx context.Context, h hydration, postings []P, seen func(externalID string) bool, gate DetailGate, order func([]P), base func(P) Job, label func(P) any, detail func(context.Context, P) (Job, bool, error)) ([]Job, error) {
	return kit.HydrateNew(ctx, h, postings, seen, gate, order, base, label, detail)
}

type hydration = kit.Hydration

func fetchDetailsStream[P any](postings []P, workers int, fetch func(P) (Job, bool), emit func(Job)) {
	kit.FetchDetailsStream(postings, workers, fetch, emit)
}
func distinctJoin[T any](items []T, sep string, label func(T) string) string {
	return kit.DistinctJoin(items, sep, label)
}

// LDJobPostings decodes EVERY schema.org JobPosting block on the page, for listing pages that
// inline multiple postings as separate ld+json blocks (e.g. a static careers page that renders
// each vacancy's JobPosting alongside it). Unlike LDJobPosting (first block only) it walks all
// ld+json scripts and returns each posting's raw JSON so a multi-job adapter maps every one.
func LDJobPostings(root *html.Node) []json.RawMessage { return kit.LDJobPostings(root) }

// LDJobPosting is the exported form of ldJobPosting, for sibling packages that parse a
// server-rendered detail page into a sources.Job (e.g. internal/ingest/linksource).
func LDJobPosting(root *html.Node, v any) bool { return kit.LDJobPosting(root, v) }
