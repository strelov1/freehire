package skilltag

// Option configures a Parse or Canonicalize call. The zero set is job-safe (default).
type Option func(*options)

type options struct {
	resumeAcronyms  bool
	acronymCategory string
	skillList       bool
	spellingsOnly   bool
	jobTitle        string
}

// WithJobTitle also checks the title for language-work phrases.
func WithJobTitle(title string) Option {
	return func(o *options) { o.jobTitle = title }
}

// WithResumeAcronyms enables the résumé-scoped acronym tier (resumeAcronyms, e.g.
// RAG) for a Parse or Canonicalize call. Job/vacancy callers omit it so those
// acronyms never tag job facets; a caller resolving a candidate's own asserted
// skills (handler.ExtractResumeProfile, an experience atom's Skills/Stack, a
// profile's claimed skills) sets it. The text is then a person's own, so Parse keeps the
// sentences it skips in a posting (companyLines).
func WithResumeAcronyms() Option {
	return func(o *options) { o.resumeAcronyms = true }
}

// WithSpellingsOnly leaves out the finance phrases: they file several kinds of one craft under a
// canonical ("market risk" and "operational risk" are both risk-management). Both kinds find the
// same jobs, but one is not a spelling of the other. The CV editor asks exactly that before it lets
// a claim through (cvedit.grounds).
func WithSpellingsOnly() Option {
	return func(o *options) { o.spellingsOnly = true }
}

// WithAcronymCategory enables the category-scoped acronym tier
// (categoryScopedAcronyms, e.g. RAG) for a Parse call, resolving an acronym
// only when category is on that acronym's own allow-list. The job ingest path
// (internal/job/jobderive) passes the job's already-resolved category; every other
// caller omits it, so the tier stays off by default.
func WithAcronymCategory(category string) Option {
	return func(o *options) { o.acronymCategory = category }
}

// WithSkillList tells a Parse call that the text is a list of skill names — a CV's
// Skills section, an aggregator's structured skill tags — rather than prose. It turns
// off the proper-noun capital rule (properNounWords): a list carries no English verb
// for "react" to be, so a lowercase "react, typescript" names the framework. The
// corroboration rule still applies.
func WithSkillList() Option {
	return func(o *options) { o.skillList = true }
}
