package skilltag

import (
	"maps"
	"slices"
	"strings"

	"github.com/strelov1/freehire/internal/platform/regexp"
)

// phraseExact keys phraseAliases by their separator-collapsed lowercase form, for whole-token
// equality rather than the containment Parse needs: "react native", "react-native" and
// "React_Native" share one key, while a sentence merely CONTAINING the alias does not match.
var phraseExact = func() map[string]string {
	out := make(map[string]string, len(phraseAliases))
	for _, p := range phraseAliases {
		out[collapseSeparators(strings.ToLower(p.alias))] = p.canonical
	}
	return out
}()

// collapseSeparators reduces every run of '-'/'_'/whitespace to a single space. Punctuation that
// belongs to a canonical token (., #, +, /) is untouched, as in the phrase matcher.
func collapseSeparators(s string) string {
	return strings.TrimSpace(sepRE.ReplaceAllString(s, " "))
}

// canonicalSet is every canonical slug reachable through an unambiguous route (a word alias, a
// phrase alias, or a shared acronym), so a caller may hand over that canonical form directly.
//
// A canonical is not automatically an alias of itself: "golang" resolves to "go", but the bare
// token "go" is in no alias table, because Parse reads prose where "go" is a verb. The assistant
// speaks canonical slugs ("go, react, kubernetes"), so without this tier "go" would be silently
// dropped. Parse never consults this set.
//
// resumeAcronyms' canonicals are excluded even when a phrase alias names the same canonical ("rag"
// via "retrieval augmented generation"): passing the BARE canonical here would bypass the
// résumé-only acronym gate, since a job-side n-gram caller (cvmatch) can hand over the bare token.
// The long phrase stays reachable through phraseExact; canonicalSetResume covers the bare form,
// gated behind WithResumeAcronyms.
var canonicalSet = func() map[string]struct{} {
	out := make(map[string]struct{}, len(wordAliases))
	for _, c := range wordAliases {
		out[c] = struct{}{}
	}
	for _, p := range phraseAliases {
		out[p.canonical] = struct{}{}
	}
	for _, c := range sharedAcronyms {
		out[c] = struct{}{}
	}
	for _, c := range resumeAcronyms {
		delete(out, c)
	}
	return out
}()

// canonicalSetResume is the résumé-scoped counterpart of canonicalSet: the canonicals reachable
// ONLY through resumeAcronyms, gated behind WithResumeAcronyms.
var canonicalSetResume = func() map[string]struct{} {
	out := make(map[string]struct{}, len(resumeAcronyms))
	for _, c := range resumeAcronyms {
		out[c] = struct{}{}
	}
	return out
}()

// Canonicalize resolves caller-supplied skill tokens to canonical slugs, sorted and deduplicated,
// returning nil when none resolve. It is the explicit-assertion entry to the dictionary Parse
// mines free text with, and differs from Parse in one way: the corroboration rule does not apply,
// because a token a caller hands over (a user ticking a skill, an agent recording an atom) is an
// assertion about a skill, not prose, and requiring corroboration would drop skills their owner
// stated.
//
// "Never guess" is unchanged: a token outside the dictionary emits nothing. Nor does it mine: a
// token must resolve as a WHOLE (acronym, word alias or phrase alias); a sentence yields nothing.
// A token that fails whole is retried without a leading vendor word or a trailing version
// (stripQualifiers), and the remainder must again resolve whole.
//
// Like Parse, the zero set is job-safe: the résumé-scoped acronym tier (resumeAcronyms, e.g. RAG)
// is OFF unless WithResumeAcronyms() is passed, because cvmatch canonicalizes n-grams mined from
// a VACANCY's requirement text, where a résumé-only acronym would collide with its job-side meaning.
func Canonicalize(tokens []string, opts ...Option) []string {
	var o options
	for _, fn := range opts {
		fn(&o)
	}
	out := make(map[string]struct{}, len(tokens))
	for _, tok := range tokens {
		if c, ok := canonicalizeToken(tok, o); ok {
			out[c] = struct{}{}
		}
	}
	return slices.Sorted(maps.Keys(out))
}

// canonicalizeToken resolves one whole token, trying the tiers in Parse's order: case-preserved
// acronyms (shared always, résumé only when o.resumeAcronyms), lowercase word aliases,
// separator-insensitive phrases, then an already-canonical slug.
func canonicalizeToken(tok string, o options) (string, bool) {
	cased := strings.TrimSpace(stripMarkup(tok))
	if cased == "" {
		return "", false
	}
	if c, ok := sharedAcronyms[cased]; ok {
		return c, true
	}
	if o.resumeAcronyms {
		// Case-folded: an asserted token ("design systems", "NX") is a list entry, not prose,
		// so the capital that guards these surfaces in Parse is not required here.
		for surface, c := range resumeAcronyms {
			if strings.EqualFold(cased, surface) {
				return c, true
			}
		}
	}

	norm := normalize(tok)
	if c, ok := wordAliases[norm]; ok {
		return c, true
	}
	phrase := collapseSeparators(norm)
	if c, ok := phraseExact[phrase]; ok && (!o.spellingsOnly || !financeTerms[phrase]) {
		return c, true
	}
	if _, ok := canonicalSet[norm]; ok {
		return norm, true
	}
	if o.resumeAcronyms {
		if _, ok := canonicalSetResume[norm]; ok {
			return norm, true
		}
	}
	if bare, ok := stripQualifiers(cased); ok {
		return canonicalizeToken(bare, o)
	}
	return "", false
}

// listVendors are the vendor words a structured skill list writes before a product the
// dictionary holds bare: "Apache Kafka", "Adobe Photoshop", "Microsoft SQL Server". Measured
// on prod 2026-11-30 among the LLM's skill lists. Deliberately absent: aws, azure and google,
// whose products are their own canonicals or would collapse into a generic word ("Azure
// DevOps" is not the devops practice).
var listVendors = map[string]struct{}{"apache": {}, "adobe": {}, "microsoft": {}, "ms": {}}

// stripQualifiers drops ONE qualifier from a token that failed to resolve whole: a leading
// vendor word, else a trailing version number ("OAuth 2.0", "Angular 17"). One at a time, so
// "Microsoft Dynamics 365" is retried as "Dynamics 365" (a canonical's alias) before the
// version goes. It never mines: the caller retries the remainder as a whole token.
func stripQualifiers(tok string) (string, bool) {
	words := strings.Fields(tok)
	if len(words) < 2 {
		return "", false
	}
	if _, ok := listVendors[strings.ToLower(words[0])]; ok {
		// A vendor product named after another technology is that vendor's own product: "Adobe
		// Express" (or "Adobe Express 2024") is not the Node.js framework. properNounWords are
		// exactly those names; "Adobe Illustrator" and "Apache Maven" still resolve.
		product := words[1:]
		if len(product) > 1 && versionRE.MatchString(product[len(product)-1]) {
			product = product[:len(product)-1]
		}
		if len(product) == 1 && properNounWords[strings.ToLower(product[0])] {
			return "", false
		}
		return strings.Join(words[1:], " "), true
	}
	if versionRE.MatchString(words[len(words)-1]) {
		return strings.Join(words[:len(words)-1], " "), true
	}
	return "", false
}

// versionRE matches a bare version number: "2.0", "v17", "3.11".
var versionRE = regexp.MustCompile(`^[vV]?\d+(\.\d+)*$`)

// emittable is Canonicals as a set, built once for Resolve.
var emittable = func() map[string]struct{} {
	out := map[string]struct{}{}
	for _, c := range Canonicals() {
		out[c] = struct{}{}
	}
	return out
}()

// Resolve reads one search-filter value as the skill a posting's `skills` facet would carry: a
// canonical this package emits passes as itself, anything else goes through Canonicalize (so
// "golang" reaches postings tagged "go"). ok is false for a value that is neither.
//
// Every emitted canonical passes, résumé-scoped and category-scoped acronyms included: a filter
// value is not prose, and "rag" is a tag postings carry, so refusing it would report a working
// filter as unknown.
func Resolve(value string) (string, bool) {
	norm := normalize(value)
	if _, ok := emittable[norm]; ok {
		return norm, true
	}
	for surface, canonical := range sharedAcronyms {
		if strings.EqualFold(norm, surface) {
			return canonical, true
		}
	}
	// A filter selects a skill rather than mining prose: accept the acronyms the glossary advertises
	// even when Parse needs a category to disambiguate them (TPM can mean technical program manager).
	for surface, scoped := range categoryScopedAcronyms {
		if strings.EqualFold(norm, surface) {
			return scoped.canonical, true
		}
	}
	return canonicalizeToken(value, options{})
}
