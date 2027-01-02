package courses

import (
	"crypto/sha256"
	"encoding/hex"
	"math"
	"strconv"
	"strings"
	"unicode"

	"github.com/strelov1/freehire/internal/dict/certification"
	"github.com/strelov1/freehire/internal/dict/normalize"
	"github.com/strelov1/freehire/internal/platform/htmltext"
	"github.com/strelov1/freehire/internal/platform/regexp"
)

// maxSlugBase bounds the title part of a slug so a long title still gives a usable URL.
const maxSlugBase = 60

// maxSummary bounds the stored summary: the page links out for the full description.
const maxSummary = 600

// Slug is a course's URL key: its title slugged, plus a short hash of (source, external
// id) so two courses with one title never collide and the key never changes.
func Slug(source, externalID, title string) string {
	base := normalize.Slug(title)
	if len(base) > maxSlugBase {
		base = strings.TrimRight(base[:maxSlugBase], "-")
	}
	sum := sha256.Sum256([]byte(source + "\x00" + externalID))
	suffix := hex.EncodeToString(sum[:])[:8]
	if base == "" {
		return "course-" + suffix
	}
	return base + "-" + suffix
}

// describe fills the fields read from a course's description: the short summary and the
// skills, which are read from the whole text.
func (c *Course) describe(description string) {
	text := plainText(htmltext.ToTextFull(description))
	c.Summary = htmltext.Excerpt(text, maxSummary)
	c.Skills = courseSkills(c.Title + ". " + text)
	c.Certifications = certification.Mentioned(c.Title, text)
}

var languageRe = regexp.MustCompile(`^[a-z]{2}$`)

// primaryLanguage is the primary subtag of a language tag ("pt-BR" is "pt"), or "".
func primaryLanguage(tag string) string {
	primary, _, _ := strings.Cut(strings.ReplaceAll(strings.ToLower(tag), "_", "-"), "-")
	if !languageRe.MatchString(primary) {
		return ""
	}
	return primary
}

// spellings are the names text search would cut down ("C#" and "C++" are both read as "c"),
// as the search column spells them: courses_search_spelling (migration 0363) is the same
// list, less the first rule, which only a query needs.
var spellings = []struct {
	re   *regexp.Regexp
	with string
}{
	// An excluded "C/C++" stays excluded on both of its words.
	{regexp.MustCompile(`(?i)(^|\s)-c/c\+\+`), "${1}-c -cpp"},
	{regexp.MustCompile(`(?i)(^|[^a-z0-9_])c/c\+\+`), "${1}c cpp"},
	{regexp.MustCompile(`(?i)(^|[^a-z0-9_])c\+\+`), "${1}cpp"},
	{regexp.MustCompile(`(?i)(^|[^a-z0-9_])c#`), "${1}csharp"},
	{regexp.MustCompile(`(?i)(^|[^a-z0-9_])f#`), "${1}fsharp"},
}

// SearchText is a query spelled as the search column is. Only the names are replaced, so the
// quoting and negation of web search stay around them.
func SearchText(q string) string {
	q = strings.Join(strings.Fields(q), " ")
	for _, s := range spellings {
		q = s.re.ReplaceAllString(q, s.with)
	}
	return q
}

// BoundQuery is q cut to at most limit characters. A word the cut would halve is dropped
// (half a word matches nothing), unless it is all there is.
func BoundQuery(q string, limit int) string {
	all := []rune(strings.TrimSpace(q))
	if len(all) <= limit {
		return string(all)
	}
	cut := string(all[:limit])
	if !unicode.IsSpace(all[limit]) {
		if at := strings.LastIndexFunc(cut, unicode.IsSpace); at > 0 {
			cut = cut[:at]
		}
	}
	return strings.TrimSpace(cut)
}

// workloadRe reads a workload that states one total: "2 hours", "4h 30m", "About 7.5 hours
// (…)". A range, a rate per week or a sentence does not match the whole string.
var workloadRe = regexp.MustCompile(`^(?:about |approximately )?(\d+(?:\.\d+)?) ?` +
	`(hours?|horas?|heures?|h|minutes?|mins?)` +
	`(?:(?: and)? (\d+) ?(?:minutes?|mins?|m))?` +
	`(?:,? +less than one week)?(?: \([^)]*\))?\.?$`)

// workloadHours is the total a free-text workload states, in hours, or nil.
func workloadHours(text string) *float64 {
	m := workloadRe.FindStringSubmatch(strings.ToLower(strings.TrimSpace(text)))
	if m == nil {
		return nil
	}
	n, err := strconv.ParseFloat(m[1], 64)
	if err != nil {
		return nil
	}
	if strings.HasPrefix(m[2], "m") {
		n /= 60
	}
	if extra, err := strconv.Atoi(m[3]); err == nil {
		n += float64(extra) / 60
	}
	return hours(n)
}

// hours rounds a duration to a hundredth of an hour, which keeps the minute the page words a
// short course in; a duration that rounds to nothing is none.
func hours(n float64) *float64 {
	n = math.Round(n*100) / 100
	if n <= 0 {
		return nil
	}
	return &n
}
