package events

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"html"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/strelov1/freehire/internal/dict/location"
	"github.com/strelov1/freehire/internal/dict/normalize"
	"github.com/strelov1/freehire/internal/ingest/sources/kit"
	"github.com/strelov1/freehire/internal/platform/htmltext"
	"github.com/strelov1/freehire/internal/platform/regexp"
)

// maxSlugBase bounds the title part of a slug so a long title still gives a usable URL.
const maxSlugBase = 60

// maxSummary bounds the stored summary: the page links out for the full description.
const maxSummary = 600

// Slug is an event's URL key: its title slugged, plus a short hash of (source, external
// id) so two events with one title never collide and the key never changes.
func Slug(source, externalID, title string) string {
	base := normalize.Slug(title)
	if len(base) > maxSlugBase {
		base = strings.TrimRight(base[:maxSlugBase], "-")
	}
	sum := sha256.Sum256([]byte(source + "\x00" + externalID))
	suffix := hex.EncodeToString(sum[:])[:8]
	if base == "" {
		return "event-" + suffix
	}
	return base + "-" + suffix
}

var yearRe = regexp.MustCompile(`\b(19|20)\d{2}\b|'\d{2}\b`)

// NormTitle is the cross-source match key: transliterated, lowercased, years ("2026",
// "'26") and punctuation dropped, so "HackMIT 2026" on one platform and "HackMIT" on
// another meet.
func NormTitle(title string) string {
	s := yearRe.ReplaceAllString(strings.ToLower(title), " ")
	return strings.ReplaceAll(normalize.Slug(s), "-", " ")
}

// Place resolves a free-text location to a canonical city and a lowercase alpha-2 country
// through freehire's geography dictionary. Either is "" when the dictionary is silent: an
// unknown place is left blank, never guessed.
func Place(text string) (city, country string) {
	geo := location.Parse(text)
	if len(geo.Cities) > 0 {
		city = geo.Cities[0]
	}
	if len(geo.Countries) == 1 {
		country = geo.Countries[0]
	}
	return city, country
}

// Country maps a country value (alpha-2, alpha-3 or a name) to lowercase alpha-2, falling
// back to the location parser for spellings like "U.S.A.".
func Country(v string) string {
	if c := location.NormalizeCountry(v); c != "" {
		return c
	}
	_, c := Place(v)
	return c
}

// Summarize turns an HTML or plain description into a short plain-text summary.
func Summarize(s string) string {
	s = strings.Join(strings.Fields(htmltext.ToText(s)), " ")
	if len(s) <= maxSummary {
		return s
	}
	cut := strings.LastIndexFunc(s[:maxSummary], unicode.IsSpace)
	if cut <= 0 {
		// No space to break at: cut on a character boundary, never inside one.
		cut = maxSummary
		for cut > 0 && !utf8.RuneStart(s[cut]) {
			cut--
		}
	}
	return s[:cut] + "…"
}

var tagRe = regexp.MustCompile(`<[^>]*>`)

// Prize cleans a prize amount the source renders as HTML ("$<span>120,000</span>") and
// reads its dollar value when it is in dollars. Tags are cut, not turned into spaces:
// they sit inside the figure. A zero pool ("$0", Devpost's no-cash hackathons) is no prize.
func Prize(raw string) (text string, usd *int64) {
	text = strings.Join(strings.Fields(html.UnescapeString(tagRe.ReplaceAllString(raw, ""))), " ")
	if !strings.HasPrefix(text, "$") {
		return text, nil
	}
	digits := strings.Map(func(r rune) rune {
		if unicode.IsDigit(r) {
			return r
		}
		if r == ',' {
			return -1
		}
		return ' '
	}, text[1:])
	fields := strings.Fields(digits)
	if len(fields) == 0 {
		return text, nil
	}
	n, err := strconv.ParseInt(fields[0], 10, 64)
	if err != nil {
		return text, nil
	}
	if n == 0 {
		return "", nil
	}
	return text, &n
}

// endOfDay is the last second of a date, for sources that give an end DATE: an event
// ending "Dec 22" runs through that day.
func endOfDay(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 23, 59, 59, 0, time.UTC)
}

// ptr returns a pointer to v.
func ptr[T any](v T) *T { return &v }

// validSpan drops an end before the start, which events_span_check would refuse.
func validSpan(e *Event) {
	if e.EndsAt != nil && e.EndsAt.Before(e.StartsAt) {
		e.EndsAt = nil
	}
}

// notFound reports a 404 from a source: a page or file that does not exist (yet), which
// an adapter skips, unlike an outage, which fails the run.
func notFound(err error) bool {
	var status *kit.StatusError
	return errors.As(err, &status) && status.Code == http.StatusNotFound
}
