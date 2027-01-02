package courses

import (
	"github.com/strelov1/freehire/internal/dict/skilltag"
	"github.com/strelov1/freehire/internal/platform/regexp"
)

// homonym is a skill spelled like an everyday or a scientific word. The dictionary is tuned
// to job postings, where the word nearly always means the technology; a course catalogue
// covers physics, medicine and planning too. So on a course the word counts only when the
// text also shows its software sense.
type homonym struct {
	word     *regexp.Regexp // what the dictionary would read as the skill
	evidence *regexp.Regexp // any match means the software is meant
	other    *regexp.Regexp // phrases that are never the software, dropped first; may be nil
}

var homonyms = []homonym{
	{ // angular momentum; React and Vue by their capital, since bodies react
		word:     regexp.MustCompile(`(?i)\bangular\b`),
		evidence: regexp.MustCompile(`(?i)\b(?:typescript|javascript|front[- ]?end|full[- ]?stack|web (?:app|application|develop)\w*|angular ?js|rxjs|node\.?js|ionic|svelte|directives|(?-i:React|Vue)|angular (?:app|application|developer|project|component|cli|signals|framework|development|testing|course)s?)\b`),
	},
	{ // point de vue
		word:     regexp.MustCompile(`(?i)\bvue\b`),
		evidence: regexp.MustCompile(`(?i)\b(?:vue\.?js|vue ?[23]|nuxt|javascript|typescript|front[- ]?end|react|angular|svelte)\b`),
	},
	{ // atrial flutter
		word:     regexp.MustCompile(`(?i)\bflutter\b`),
		evidence: regexp.MustCompile(`(?i)\b(?:dart|android|ios|mobile|apps?|firebase|widgets?|cross[- ]platform|vertex ai|gemini|hot reload|flutter (?:application|development|template|sdk|project|developer)s?)\b`),
	},
	{ // Master in City Planning
		word:     regexp.MustCompile(`(?i)\bmcp\b`),
		evidence: regexp.MustCompile(`(?i)model[- ]context[- ]protocol|\b(?:ai|ia|ki|llms?|agents?|agentic|claude|anthropic|copilot|gemini|n8n|mcp (?:server|tool|toolbox)s?)\b`),
	},
	{ // spark ignition
		word:     regexp.MustCompile(`(?i)\bspark\b`),
		evidence: regexp.MustCompile(`(?i)\b(?:apache|pyspark|databricks|hadoop|big data|scala|sql|spark[- ](?:job|cluster|streaming)s?|dataproc|olap|kubernetes|microsoft fabric|data (?:engineer|engineering|pipeline|processing|lake)s?|lakehouse|etl|kafka|delta lake|mllib)\b`),
	},
	{ // auto assembly plants, genome assembly
		word:     regexp.MustCompile(`(?i)\bassembly\b`),
		evidence: regexp.MustCompile(`(?i)\b(?:assembly (?:language|code|programming)|assembler|disassembl\w+|x86|risc[- ]?v|machine (?:code|language)|reverse engineering|malware|computer (?:architecture|organi[sz]ation)|microcontrollers?)\b|\b(?-i:ARM|MIPS)\b`),
	},
	{ // "the notion of": the product is written with a capital
		word:     regexp.MustCompile(`(?i)\bnotion\b`),
		evidence: regexp.MustCompile(`\bNotion\b`),
		other:    regexp.MustCompile(`(?i)\bnotion (?:of|that|de)\b`),
	},
	{ // the spring term
		word:     regexp.MustCompile(`(?i)\bspring\b`),
		evidence: regexp.MustCompile(`(?i)\b(?:spring[ -]?(?:boot|framework|mvc|data|security|cloud|webflux|batch)|pet ?clinic|java|jpa|hibernate|microservices?)\b`),
		other:    regexp.MustCompile(`(?i)\bspring (?:(?:19|20)\d\d|semester|term|break)\b`),
	},
}

// courseSkills reads the skills of a course's title and description. A homonym without its
// evidence is taken out of the text before the dictionary sees it, so that it cannot vouch
// for another ambiguous word either.
func courseSkills(text string) []string {
	for _, h := range homonyms {
		if h.other != nil {
			text = h.other.ReplaceAllString(text, " ")
		}
		if !h.evidence.MatchString(text) {
			text = h.word.ReplaceAllString(text, " ")
		}
	}
	return skilltag.Parse(text)
}
