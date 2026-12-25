package skilltag

// notACompetency lists the canonicals that name something a JOB is or uses rather than
// something a person knows how to do: a delivery or business model (saas, iaas), or a vendor
// (openai, anthropic, mistral — the companies; their products claude and chatgpt stay out
// of this set). The search facet keeps them, since "/jobs?skills=saas" is a useful filter
// and dropping a canonical breaks existing links and needs a backfill + reindex. Only the
// candidate match panel reads this set: there "Missing: SaaS" means nothing (freehire#4605).
//
// Deliberately NOT here: standards and regulations a role is really about (gdpr, iso-27001,
// soc-2) and ordinary tools (datadog, newrelic) — people put those on a CV. A canonical
// belongs here only when nobody would ever write it on a CV as a skill they hold.
var notACompetency = map[string]bool{
	"anthropic": true,
	"iaas":      true,
	"mistral":   true,
	"openai":    true,
	"saas":      true,
}

// NotACompetency reports whether the canonical names a job's property (business model,
// vendor) rather than a personal competency. Read by the match panel only; the facet and
// the index keep the tag.
func NotACompetency(canonical string) bool {
	return notACompetency[canonical]
}
