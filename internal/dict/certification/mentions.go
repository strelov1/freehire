package certification

import (
	"maps"
	"slices"
	"strings"
	"unicode"

	"github.com/strelov1/freehire/internal/platform/regexp"
)

// examCodes maps a vendor's exam code, as the vendor writes it, to the certification it is
// an exam of. Microsoft's are in microsoft.go.
var examCodes = merged(microsoftExamCodes, map[string]string{
	// AWS.
	"CLF-C02": "aws-cloud-practitioner",
	"AIF-C01": "aws-ai-practitioner",
	"SAA-C02": "aws-solutions-architect",
	"SAA-C03": "aws-solutions-architect",
	"DVA-C02": "aws-developer",
	"SOA-C02": "aws-sysops-administrator",
	"SOA-C03": "aws-sysops-administrator",
	"DEA-C01": "aws-data-engineer",
	"MLA-C01": "aws-machine-learning-engineer",
	"SAP-C02": "aws-solutions-architect-professional",
	"DOP-C02": "aws-devops-engineer",
	"AIP-C01": "aws-generative-ai-developer",
	"SCS-C02": "aws-security-specialty",
	"SCS-C03": "aws-security-specialty",

	// CompTIA.
	"220-1101": "comptia-a-plus",
	"220-1102": "comptia-a-plus",
	"220-1201": "comptia-a-plus",
	"220-1202": "comptia-a-plus",
	"N10-008":  "comptia-network-plus",
	"N10-009":  "comptia-network-plus",
	"SY0-601":  "comptia-security-plus",
	"SY0-701":  "comptia-security-plus",
	"CS0-003":  "comptia-cysa-plus",
	"CS0-004":  "comptia-cysa-plus",
	"PT0-002":  "comptia-pentest-plus",
	"PT0-003":  "comptia-pentest-plus",
	"CAS-004":  "comptia-securityx",
	"CAS-005":  "comptia-securityx",
	"XK0-005":  "comptia-linux-plus",
	"XK0-006":  "comptia-linux-plus",
	"CV0-003":  "comptia-cloud-plus",
	"CV0-004":  "comptia-cloud-plus",
	"SK0-005":  "comptia-server-plus",
	"DA0-001":  "comptia-data-plus",
	"DA0-002":  "comptia-data-plus",
	"PK0-005":  "comptia-project-plus",
})

// ForExam is the certification an exam code, in capitals, belongs to.
func ForExam(code string) (string, bool) {
	slug, ok := examCodes[code]
	return slug, ok
}

// titleAcronyms name a certification when a title writes them as here. A description drops
// them in passing ("ITIL processes", "CISA's advisories"), and CPA, CIA, CSM and CSP mean
// other things even in a title.
var titleAcronyms = []string{
	"CISSP", "CCSP", "SSCP", "CSSLP", "CGRC", "CISA", "CISM", "CRISC", "CGEIT", "CDPSE",
	"CCNA", "CCNP", "CCIE", "CKA", "CKAD", "CKS", "KCNA", "KCSA", "LFCS", "RHCSA", "RHCE",
	"OSCP", "OSWE", "OSEP", "GSEC", "CEH", "PMP", "CSPO", "PSPO", "ITIL", "PRINCE2", "CFA",
	"ACCA", "NEBOSH", "IOSH", "HAZWOPER", "CHMM", "CMRP", "SHRM-CP", "Security+",
	"Network+", "CySA+", "PenTest+", "SecurityX", "Linux+",
}

// textNames are programme names that the rule in nameIn would not recognise as one.
var textNames = []string{"chartered financial analyst", "cloud digital leader", "project management professional"}

// titleOnlyNames are names that a description uses for the job or the subject.
var titleOnlyNames = []string{"associate cloud engineer"}

// Where a name in free text means the certification.
const (
	nowhere = iota
	inTitle
	anywhere
)

// nameIn says where a dictionary name is explicit enough to count. "AWS Solutions
// Architect" is a job and "Azure fundamentals" a topic, while a name that says "certified",
// names its vendor or ends in its level is the programme.
func nameIn(name string) int {
	switch {
	case slices.Contains(textNames, name):
		return anywhere
	case slices.Contains(titleOnlyNames, name):
		return inTitle
	case !strings.Contains(name, " "), name == "certified in cybersecurity":
		return nowhere
	case strings.Contains(name, "certified"),
		strings.HasPrefix(name, "comptia "), strings.HasPrefix(name, "google cloud "),
		strings.HasSuffix(name, " associate"), strings.HasSuffix(name, " expert"),
		strings.HasSuffix(name, " specialty"):
		return anywhere
	case strings.HasSuffix(name, " fundamentals"):
		return inTitle
	}
	return nowhere
}

// titleNames are the dictionary's names that count in a title, bodyNames those that count
// in a description too, both by their words; longestName is the most words one has.
var titleNames, bodyNames, longestName = func() (title, body map[string]string, longest int) {
	title, body = map[string]string{}, map[string]string{}
	index := func(name, slug string, where int) {
		if where == nowhere {
			return
		}
		w := words(name)
		longest = max(longest, len(w))
		title[strings.Join(w, " ")] = slug
		if where == anywhere {
			body[strings.Join(w, " ")] = slug
		}
	}
	for name, slug := range merged(aliases, catalogueAliases, microsoftAliases) {
		index(name, slug, nameIn(name))
	}
	// The vendor's own "… Certified:" makes a name the programme, whatever it ends in.
	for name, slug := range microsoftAliases {
		index("microsoft certified "+name, slug, anywhere)
		index("github certified "+name, slug, anywhere)
	}
	return title, body, longest
}()

// A hyphenated run of capitals and digits with whatever letters are glued to it, so that a
// code inside a longer one, or inside an identifier, is not read.
var codeLike = regexp.MustCompile(`[A-Za-z0-9_]+(?:-[A-Z0-9]+)+[A-Za-z0-9_]*`)

// Mentioned returns the certifications a text about one subject names outright, such as a
// course by its title and description: an exam code, or a programme's name, in either, and
// an acronym in the title. Sorted and deduplicated, nil when there are none.
func Mentioned(title, text string) []string {
	out := map[string]struct{}{}
	add := func(slug string) { out[slug] = struct{}{} }
	for _, s := range []string{title, text} {
		for _, code := range codeLike.FindAllString(s, -1) {
			// Underscores around a code are Markdown emphasis.
			if slug, ok := examCodes[strings.Trim(code, "_")]; ok {
				add(slug)
			}
		}
	}
	addNames(words(title), titleNames, add)
	addNames(words(text), bodyNames, add)
	addAcronyms(title, add)
	return slices.Sorted(maps.Keys(out))
}

// addNames reads the longest name that starts at each word.
func addNames(w []string, names map[string]string, add func(string)) {
	for i := 0; i < len(w); i++ {
		for n := min(longestName, len(w)-i); n > 1; n-- {
			slug, ok := names[strings.Join(w[i:i+n], " ")]
			if !ok {
				continue
			}
			// "… Project Management Professional Certificate" is a course series of its own.
			series := w[i+n-1] == "professional" && i+n < len(w) && strings.HasPrefix(w[i+n], "certificate")
			if !series {
				add(slug)
			}
			i += n - 1
			break
		}
	}
}

func addAcronyms(title string, add func(string)) {
	known := func(word string) bool {
		if !slices.Contains(titleAcronyms, word) {
			return false
		}
		for _, slug := range CanonicalizeListed([]string{word}) {
			add(slug)
		}
		return true
	}
	for _, word := range strings.FieldsFunc(title, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '+' && r != '-'
	}) {
		// "SHRM-CP" is one acronym, "CCNA-level" holds one.
		if !known(word) {
			for _, part := range strings.Split(word, "-") {
				known(part)
			}
		}
	}
}

// words are the lower-cased words of a text, however the words of a name were joined.
func words(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return unicode.IsSpace(r) || strings.ContainsRune(`-–—_:()/,;.!?"'[]|*’“”«»®™`, r)
	})
}

func merged(tables ...map[string]string) map[string]string {
	out := map[string]string{}
	for _, t := range tables {
		maps.Copy(out, t)
	}
	return out
}
