package search

import (
	"strings"
	"time"
	"unicode"

	"github.com/strelov1/freehire/internal/ai/aiarchetype"
	"github.com/strelov1/freehire/internal/dict/roletype"
	"github.com/strelov1/freehire/internal/dict/skilltag"
	"github.com/strelov1/freehire/internal/dict/skillvec"
	"github.com/strelov1/freehire/internal/job/jobview"
	"github.com/strelov1/freehire/internal/platform/db"
)

// maxIndexedDescriptionRunes caps the description HTML the search document carries for
// display (the swipe deck renders a hit's description). It is not searched: keyword matching
// reads descriptionTextField. The full text stays in Postgres.
const maxIndexedDescriptionRunes = 1000

// maxSearchedDescriptionRunes caps the plain text `q` matches in a description. Searching the
// HTML spent the cap on markup (a 1000-rune cap held about a quarter of the text) and indexed
// tag names as words. 2000 runes of text cover about half of it. The inverted index over this
// field dominates index size, and a swap rebuild holds the old and new index side by side:
// measured on 35k prod documents (2026-12-09), 2000 grows the index 1.40x, 4000 1.75x, which
// no longer fits the Meilisearch host's disk twice.
const maxSearchedDescriptionRunes = 2000

// descriptionTextField is the searchable plain-text description; the public q_fields name
// "description" resolves to it (QFieldsFromValues).
const descriptionTextField = "description_text"

// JobDocument is a job as stored in the Meilisearch index: the internal id (primary key)
// plus the public jobview.Job wire shape, flattened into one JSON object. The id is never
// returned to clients. Enrichment facets are filtered via dot paths ("enrichment.seniority").
type JobDocument struct {
	// IsClosed is internal search state. A full replacement of an open job
	// clears the marker, while legacy documents without it remain searchable.
	IsClosed bool `json:"is_closed,omitempty"`
	// IsDuplicate hides a retained copy without discarding its text and vectors.
	IsDuplicate bool  `json:"is_duplicate,omitempty"`
	ID          int64 `json:"id"`
	jobview.Job
	// DescriptionText is the description as plain text, capped at maxSearchedDescriptionRunes,
	// plus the posting's skills that text does not name (withSkillNames): what `q` matches. It
	// never reaches a client, which serves the embedded jobview.Job.
	DescriptionText string `json:"description_text,omitempty"`
	// PostedTS is the effective posting date in unix seconds, for the "posted within N days"
	// range filter (Meili ranges need a number). Kept off jobview.Job so it is never served.
	PostedTS int64 `json:"posted_ts"`
	// CreatedTS is when ingest first wrote the row, in unix seconds. It backs the "open within
	// N days" bound: some boards restate PostedTS on every crawl (fake_freshness), while
	// created_at cannot be rewritten by a source.
	CreatedTS int64 `json:"created_ts"`
	// AIArchetype is derived at index time from resolved skills and category; empty outside
	// ai_engineering/ml_ai or when no rule matches. Backs the ai_archetype facet, not served.
	AIArchetype string `json:"ai_archetype"`
	// RoleType is "people_manager" when the title names a people-management role. Empty means
	// "no marker found", never "individual contributor" (see internal/dict/roletype). Backs the
	// role_type facet, not served; a reindex reaches existing postings.
	RoleType string `json:"role_type"`
	// SourceType is the posting's source kind (one of vocab.SourceTypeValues), empty when no
	// kind applies. The caller resolves it because sources.ProviderKind is not importable here.
	//
	// The key is written even when empty: Meilisearch's `!=` does not match a document lacking
	// the attribute, so omitting it would make source_type_exclude=aggregator drop every
	// unclassified posting.
	SourceType string `json:"source_type"`
	// MultiCountry is true when the posting names more than one country and is not hybrid or
	// onsite: its geography is a reach list (a worldwide remote role), not one place. Offices in
	// several countries stay single-place postings, so they keep showing under countries_only. It backs `countries_only`. Written
	// only when true, so the negative is asked as NOT of the positive (see countries_only in
	// query_filter.go), which also reaches documents indexed before the attribute existed.
	MultiCountry bool `json:"multi_country,omitempty"`
	// AIInterview is true when the company has at least one un-retracted AI-interview report.
	// Kept beside the count because filtering an integer would be an unguessable range query.
	// Not served.
	//
	// Written only when true, so the negative is asked as NOT of the positive (see
	// aiInterviewFragment), which also reaches documents that omit it.
	AIInterview bool `json:"ai_interview,omitempty"`
	// Sponsored is true while a paid campaign on the job is serving (active, budget left,
	// today's daily cap not reached) and SponsoredCPC is the highest cost per click among such
	// campaigns, in cents. Written only when true; they back the sponsored search slot and are
	// never served: the doc's own fields shadow jobview.Job.Sponsored, the served flag, which the
	// handler sets only on a hit it places as an ad.
	Sponsored    bool  `json:"sponsored,omitempty"`
	SponsoredCPC int64 `json:"sponsored_cpc,omitempty"`
	// Vectors carries the skill vector under Meilisearch's reserved `_vectors` key, the
	// userProvided embedder behind the match sort (see internal/dict/skillvec). Not served.
	//
	// The key is ALWAYS present. {skills: nil} serialises as `"skills":null`, Meilisearch's
	// opt-out: it declines a vector and clears a stored one. Omitting the key makes Meilisearch
	// reject the whole document ("no vectors provided for document").
	Vectors DocumentVectors `json:"_vectors"`
}

// DocumentVectors is a document's `_vectors` object: one always-serialised field per
// declared embedder (see JobDocument.Vectors). A struct so a writer cannot omit an embedder;
// TestDocumentVectorsKeysMatchEmbedders pins the JSON names.
type DocumentVectors struct {
	// Skills is the match sort's single skill vector.
	Skills []float32 `json:"skills"`
}

// SkillEmbedder names the embedder carrying skill vectors, shared by the document's _vectors
// and the hybrid search request so the two sides cannot drift.
const SkillEmbedder = "skills"

// FromJob maps a job row to its index document. Empty enrichment yields the zero Enrichment.
// Geography and work_mode ride top-level as the resolved union of parsed-location and
// enrichment values. The reality signal is not set here (it needs the caller's clock and
// cluster counts); the caller attaches it via doc.Reality.
//
// sourceType is a parameter, not attached later, because a forgotten attach would silently
// drop the posting from every source_type filter.
func FromJob(j db.Job, sourceType string) (JobDocument, error) {
	view, err := jobview.FromRow(j)
	if err != nil {
		return JobDocument{}, err
	}
	// jobview serves the dictionary column, or the model's category where the column is empty.
	// A posting neither files is indexed under the residual "other" bucket (#4412).
	category := view.Enrichment.Category
	if category == "" {
		view.Enrichment.Category = "other"
	}
	// Cap the indexed description; the detail endpoint serves the full text from its own FromRow.
	descriptionText := withSkillNames(truncateRunes(stripToPlainText(view.Description), maxSearchedDescriptionRunes), j.Skills)
	view.Description = truncateRunes(view.Description, maxIndexedDescriptionRunes)
	doc := JobDocument{
		ID:              j.ID,
		DescriptionText: descriptionText,
		IsClosed:        j.ClosedAt.Valid,
		IsDuplicate:     j.DuplicateOf.Valid,
		Job:             view,
		AIArchetype:     aiarchetype.Derive(j.Skills, category),
		RoleType:        roletype.Derive(j.Title),
		SourceType:      sourceType,
		MultiCountry:    multiCountry(view),
		AIInterview:     view.AIInterviewReports > 0,
	}
	if eff := jobview.EffectivePostedAt(j.PostedAt, j.CreatedAt, time.Now()); eff.Valid {
		doc.PostedTS = eff.Time.Unix()
	}
	// created_at is never absent in production; the Valid guard covers a zero db.Job in tests.
	if j.CreatedAt.Valid {
		doc.CreatedTS = j.CreatedAt.Time.Unix()
	}
	// Always set the key: Meilisearch rejects a document that omits it.
	doc.Vectors = DocumentVectors{Skills: skillvec.JobVector(j.Skills)}
	return doc, nil
}

// MergeClosureGeography widens the embedded geography and keeps multi_country in step with
// it: the closure union happens after FromJob, so a union that adds a country must not leave
// the document marked single-country. It shadows the embedded Job method deliberately, so
// every writer that merges a closure gets the refreshed marker.
func (d *JobDocument) MergeClosureGeography(g jobview.ClosureGeo) {
	d.Job.MergeClosureGeography(g)
	d.MultiCountry = multiCountry(d.Job)
}

// multiCountry: an unknown work mode counts as reach, since most remote postings omit it.
func multiCountry(j jobview.Job) bool {
	return len(j.Countries) > 1 && j.WorkMode != "hybrid" && j.WorkMode != "onsite"
}

// AttachApplyQuestions sets the document's apply_questions from a batch's counts
// (applyform.QuestionCounts, which this package may not import — the writers read them and
// hand them in). A job missing from counts has no captured form and keeps the key absent:
// that is "we do not know", which the `apply_questions_max` filter must not read as short.
func (d *JobDocument) AttachApplyQuestions(counts map[int64]int) {
	if n, ok := counts[d.ID]; ok {
		d.ApplyQuestions = &n
	}
}

// DescriptionMissing reports whether a job has no visible posting body (a failed detail fetch
// is a normal, recoverable ingest state). Such a job is excluded from the index and re-enters
// once a crawl fills the body.
//
// It tests the visible text, not the raw column: an empty rich-text field arrives as markup
// with no words ("<p>&nbsp;</p>"), which the sanitizer keeps.
func DescriptionMissing(j db.Job) bool {
	return stripToPlainText(j.Description) == ""
}

// truncateRunes returns the first n runes of s (UTF-8 safe), backed off to the
// last space within the cut so a word is not split mid-token. Strings already
// within the cap are returned unchanged.
func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	cut := string(r[:n])
	if i := strings.LastIndexByte(cut, ' '); i > 0 {
		cut = cut[:i]
	}
	return cut
}

// withSkillNames appends, one per line, the names of the posting's skills that text lacks, so `q`
// finds a posting by a skill it names past the cut or spells another way ("K8s", "Kubernetes").
// A name counts as present when each of its words is, which is how the engine matches it. On 51k
// open documents (2026-12-24) 37% gained a name and the index grew by 0.9%.
func withSkillNames(text string, skills []string) string {
	present := map[string]bool{}
	for _, w := range searchWords(text) {
		present[w] = true
	}
	var b strings.Builder
	b.WriteString(text)
	for _, skill := range skills {
		for _, name := range skilltag.Spellings(skill) {
			missing := false
			for _, w := range searchWords(name) {
				if !present[w] {
					missing, present[w] = true, true
				}
			}
			if missing {
				b.WriteString("\n" + name)
			}
		}
	}
	return b.String()
}

// searchWords splits s the way the engine does: lowercase runs of letters and digits.
func searchWords(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}
