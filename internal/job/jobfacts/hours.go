package jobfacts

import (
	"math"
	"strconv"
	"strings"

	"github.com/strelov1/freehire/internal/platform/htmltext"
	"github.com/strelov1/freehire/internal/platform/regexp"
)

// HoursPerWeekCap bounds a weekly-hours figure. A larger one is a week's hours of
// operation ("available 168 hours a week"), a typo or another unit, never a schedule.
const HoursPerWeekCap = 80

// hoursNum is one weekly-hours figure, whole or with a decimal part ("37.5", "37,5"). The
// leading class keeps it from being the tail of a larger number, a decimal, a price
// ("$30") or a word ("covid19").
const hoursNum = `(\d{1,2}(?:[.,]\d{1,2})?)`

// hoursLead is what may precede the first figure; it is part of the match, so the figure
// is never the tail of "1,020", "3.20" or "$20".
const hoursLead = `(?:^|[^\w$€£¥.,])`

// hoursRange is the optional second figure and the "+" either may carry ("20+", "10-20").
const hoursRange = `\s*(\+)?(?:\s*(?:-|to|or|and|bis)\s*` + hoursNum + `\s*(\+)?)?`

// hoursWeek is the per-week unit after an hours word: "per week", "a week", "/wk", "p/w",
// "weekly", "pw", and the German "pro Woche", "/Woche", "in der Woche", "wöchentlich".
// The trailing boundary keeps "a weekend" and "per weekday" out.
const hoursWeek = `\s*(?:(?:per|a|an|each|every|/|p\.?)\s*(?:(?:work(?:ing)?|calendar)\s*)?(?:week|wk)s?\b|weekly\b|pw\b|p/w\b|(?:pro|je|/|in der|die)\s*woche\b|wöchentlich)`

var (
	// reHoursPerWeek is the figure-first statement: "20 hours per week", "10-20 hrs/week",
	// "20h/week", "20+ hours a week", "between 10 and 20 hours per week", "20 Std./Woche",
	// "20 Stunden pro Woche".
	reHoursPerWeek = regexp.MustCompile(hoursLead + hoursNum + hoursRange +
		`\s*(?:hours?|hrs?\.?|h|stunden|std\.?)` + hoursWeek)
	// reHourWeek is the compound noun: "a 40-hour work week", "37.5 hour week",
	// "32-hour workweek", "eine 40-Stunden-Woche".
	reHourWeek = regexp.MustCompile(hoursLead + hoursNum + `(?:\s*-\s*` + hoursNum + `)?` +
		`[\s-]*(?:hours?|stunden)[\s-]*(?:(?:work(?:ing)?|calendar)[\s-]*)?(?:week|woche)\b`)
	// reWeeklyHoursLabel is the label-first statement: "Hours per week: 20", "Weekly hours:
	// 37.5", "Wochenarbeitszeit: 40 Stunden" ("20 Wochenstunden" is figure-first, below).
	// The figure must not be followed by another unit ("hours per week: 3 days in office"). A
	// "+" opens the ceiling ("Hours per week: 20+"), and a repeated unit ("Weekly hours: 4 hours
	// per week of training") is part of the span, so the context after it is the allowance.
	reWeeklyHoursLabel = regexp.MustCompile(`(?:hours per week|hours/week|hours a week|weekly (?:working |work )?hours|working hours per week|wochenarbeitszeit|wochenstunden|arbeitszeit pro woche)` +
		`\s*(?:[:\-]|is|are|of|von|beträgt)?\s*(?:(up to|max\.?|maximum|bis zu|at least|min\.?|minimum|mindestens|approx\.?|approximately|about|around|ca\.?)\s*)?` +
		hoursNum + `(?:\s*(?:-|to|bis)\s*` + hoursNum + `)?\s*(\+)?(?:\s*(?:hours?|hrs?\.?|h|stunden|std\.?)(?:` + hoursWeek + `)?)?(?:[^\w%]|$)`)
	// reLabelFigureNotHours rejects a labelled figure that is not the hours: the FTE of a
	// combined "FTE/Scheduled Weekly Hours: 1.00 / 40" field, days ("weekly hours of
	// minimum 2 days per week"), an allowance ("Weekly hours: 4 training hours"), or the first
	// figure of a range the label pattern could not take whole ("Weekly hours: 20-100").
	reLabelFigureNotHours = regexp.MustCompile(`^[ \t]*(?:/\s*\d|(?:-|to|bis)\s*\d|(?:days?|tage?|shifts?|fte|training|overtime|on-call|on call|travel)\b|%)`)
	// reHTMLTag tells HTML, whose source line breaks are formatting, from plain text, whose
	// line breaks bound a line. Any tag counts: inline-only markup (<span>, <strong>) is HTML too.
	reHTMLTag = regexp.MustCompile(`(?i)</?[a-z][a-z0-9]*\b[^<>]*>`)
	// rePreBlock is a <pre> element, whose line breaks are text, not formatting.
	rePreBlock = regexp.MustCompile(`(?is)<pre\b.*?(?:</pre\s*>|$)`)
	// reWochenstunden is the German compound unit: "20 Wochenstunden", "20-30 Wochenstunden".
	reWochenstunden = regexp.MustCompile(hoursLead + hoursNum + `(?:\s*(?:-|bis)\s*` + hoursNum + `)?\s*wochenstunden\b`)

	// reHoursFloor and reHoursCeiling read the qualifier just before a figure-first match.
	reHoursFloor   = regexp.MustCompile(`\b(?:at least|a minimum of|minimum of|minimum|min\.?|no less than|not less than|mindestens)\s*$`)
	reHoursCeiling = regexp.MustCompile(`\b(?:up to|a maximum of|maximum of|maximum|max\.?|no more than|not more than|not to exceed|not exceed|less than|under|bis zu|maximal)\s*$`)

	// reHoursNotSchedule names the weekly hours that are not the job's own schedule: the
	// overtime, on-call or travel a full-time posting mentions in passing, and the hours of
	// a training or learning allowance. It is read in the text just before a statement
	// ("overtime of up to 10 hours per week"); after one, only as its object ("5 hours per
	// week of training"), since "45 hours a week (overtime available)" still states the week.
	reHoursNotSchedule = regexp.MustCompile(`\b(?:overtime|over-time|on-call|on call|travel(?:ling|ing)?|training|learning|self-study|side projects?)\b` +
		`(?:\s+(?:allowance|budget|duty|time))?\s*(?:(?:of|is|are)\b|:)?\s*` +
		`(?:up to|at most|at least|no more than|less than|about|approx\.?|approximately|around|max\.?|maximum)?\s*\(?\s*$`)
	reHoursNotScheduleAfter = regexp.MustCompile(`^\s*(?:of|in|on|for)\s+(?:paid\s+|unpaid\s+)?(?:overtime|over-time|on-call|on call|travel|training|learning|self-study|mentoring|side projects?)\b`)
)

// hoursSpan is one weekly-hours statement found in the text: its byte span and the bounds
// it states (nil for an open end).
type hoursSpan struct {
	start, end int
	min, max   *int
}

// HoursPerWeek reads the weekly working hours a posting states, as a range: min and max are
// equal for a single figure ("20 hours per week"), max is nil for a floor ("at least 20
// hours a week", "20+ hours"), and min is nil for a ceiling ("up to 30 hours a week").
// Both are nil when no weekly figure is stated.
//
// Only a figure stated PER WEEK counts. Per-day and per-month hours, a pay rate ("$30/hour"),
// a turnaround ("within 48 hours"), a shift length ("8-hour shift") and opening hours state
// nothing about the week; "part-time" alone states no figure either. A figure outside
// 1..HoursPerWeekCap is dropped. The title is read first, then the description, and the
// first statement wins: a posting states its schedule in the header, while a later figure
// is more often an allowance or an example. A statement qualified as overtime, on-call, travel
// or training is skipped (reHoursNotSchedule).
func HoursPerWeek(title, description string) (min, max *int) {
	// ToTextFull, not ToText: ToText re-wraps plain text and merges its lines, and a line break
	// is what keeps "Overtime paid" on one line out of "20 hours per week" on the next.
	// In HTML a source line break is formatting, not a boundary: only the block elements are.
	// A <pre> block keeps its line breaks as text, so only the text outside one is joined.
	if reHTMLTag.MatchString(description) {
		description = joinSourceLines(description)
	}
	for _, s := range []string{title, htmltext.ToTextFull(description)} {
		text := hoursText(s)
		if span, ok := firstHours(text); ok {
			return span.min, span.max
		}
	}
	return nil, nil
}

// joinSourceLines turns the source line breaks of HTML into spaces, outside <pre> blocks.
func joinSourceLines(html string) string {
	join := strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ")
	var b strings.Builder
	last := 0
	for _, m := range rePreBlock.FindAllStringIndex(html, -1) {
		b.WriteString(join.Replace(html[last:m[0]]))
		b.WriteString(html[m[0]:m[1]])
		last = m[1]
	}
	b.WriteString(join.Replace(html[last:]))
	return b.String()
}

// hoursText lowercases s, folds the dash variants to "-", drops the asterisks htmltext
// renders emphasis as, and collapses the spaces of each line, so one pattern reads every
// spelling. Line breaks stay: they bound the context hoursContext reads.
func hoursText(s string) string {
	s = strings.NewReplacer("–", "-", "—", "-", "‑", "-", "*", "", "\u00a0", " ").Replace(strings.ToLower(s))
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = strings.Join(strings.Fields(l), " ")
	}
	return strings.Join(lines, "\n")
}

// firstHours returns the earliest weekly-hours statement in text that is believable and not
// qualified as overtime, on-call, travel or training.
func firstHours(text string) (hoursSpan, bool) {
	var spans []hoursSpan
	for _, m := range reHoursPerWeek.FindAllStringSubmatchIndex(text, -1) {
		lo, hi := group(text, m, 1), group(text, m, 3)
		span, ok := hoursBounds(lo, hi, group(text, m, 2) != "" || group(text, m, 4) != "")
		if !ok {
			continue
		}
		if hi == "" {
			span = qualified(span, text[:m[2]])
		}
		span.start, span.end = m[2], m[1] // from the figure: the lead character may be the line break before it
		spans = append(spans, span)
	}
	for _, re := range []*regexp.Regexp{reHourWeek, reWochenstunden} {
		for _, m := range re.FindAllStringSubmatchIndex(text, -1) {
			hi := group(text, m, 2)
			if span, ok := hoursBounds(group(text, m, 1), hi, false); ok {
				if hi == "" {
					span = qualified(span, text[:m[2]])
				}
				span.start, span.end = m[2], m[1]
				spans = append(spans, span)
			}
		}
	}
	for _, m := range reWeeklyHoursLabel.FindAllStringSubmatchIndex(text, -1) {
		qualifier, hi := group(text, m, 1), group(text, m, 3)
		figureEnd := max(m[5], m[7], m[9])
		if reLabelFigureNotHours.MatchString(text[figureEnd:]) {
			continue
		}
		span, ok := hoursBounds(group(text, m, 2), hi, group(text, m, 4) != "")
		if !ok {
			continue
		}
		if hi == "" {
			span = qualified(span, qualifier)
		}
		span.start, span.end = m[0], m[1]
		spans = append(spans, span)
	}
	best := -1
	for i, s := range spans {
		before, after := hoursContext(text, s.start, s.end)
		if reHoursNotSchedule.MatchString(before) || reHoursNotScheduleAfter.MatchString(after) {
			continue
		}
		if best == -1 || s.start < spans[best].start {
			best = i
		}
	}
	if best == -1 {
		return hoursSpan{}, false
	}
	return spans[best], true
}

// qualified opens one end of a single-figure span when the text just before it says so: a
// floor ("at least 20") has no ceiling, a ceiling ("up to 30") no floor.
func qualified(span hoursSpan, before string) hoursSpan {
	switch {
	case reHoursFloor.MatchString(before):
		span.max = nil
	case reHoursCeiling.MatchString(before):
		span.min = nil
	}
	return span
}

// hoursContextBefore and hoursContextAfter bound the text hoursContext reads around a
// statement. The window before is narrow on purpose: "full-time (40 hours per week) with occasional
// travel" states the schedule, and only a qualifier next to the figure ("overtime of up to
// 10 hours per week", "5 hours per week of training") makes it something else. The window
// after only has to hold the longest object reHoursNotScheduleAfter names ("of unpaid side
// projects"); that pattern is anchored to the statement's end, so a wider window does not let
// a later "(overtime available)" count.
const (
	hoursContextBefore = 50
	hoursContextAfter  = 40
)

// hoursContext is the text before and after the statement at text[start:end], cut at a line
// break or a sentence end and at the window above.
func hoursContext(text string, start, end int) (before, after string) {
	lo := max(0, start-hoursContextBefore)
	if i := lastBoundary(text[lo:start]); i >= 0 {
		lo += i + 1
	}
	hi := min(len(text), end+hoursContextAfter)
	if i := firstBoundary(text[end:hi]); i >= 0 {
		hi = end + i
	}
	return text[lo:start], text[end:hi]
}

// lastBoundary and firstBoundary find a line break or a sentence-ending ". ", "; ", "! " or
// "? " (a bare "." is a decimal point or an abbreviation), -1 when there is none.
func lastBoundary(s string) int {
	at := strings.LastIndex(s, "\n")
	for _, b := range []string{". ", "; ", "! ", "? "} {
		at = max(at, strings.LastIndex(s, b))
	}
	return at
}

func firstBoundary(s string) int {
	at := -1
	for _, b := range []string{"\n", ". ", "; ", "! ", "? "} {
		if i := strings.Index(s, b); i >= 0 && (at < 0 || i < at) {
			at = i
		}
	}
	return at
}

// group returns submatch i of m, "" when it did not participate.
func group(text string, m []int, i int) string {
	if m[2*i] < 0 {
		return ""
	}
	return text[m[2*i]:m[2*i+1]]
}

// hoursBounds turns a figure (and an optional second one) into a range. A decimal figure
// widens to the whole hours around it (37.5 -> 37..38), so a range filter still finds it.
// plus marks a "20+" floor. It fails when a figure is outside 1..HoursPerWeekCap or the
// range is reversed.
func hoursBounds(lo, hi string, plus bool) (hoursSpan, bool) {
	a, ok := hoursFigure(lo)
	if !ok {
		return hoursSpan{}, false
	}
	minV, maxV := int(math.Floor(a)), int(math.Ceil(a))
	if hi != "" {
		b, ok := hoursFigure(hi)
		if !ok || b < a {
			return hoursSpan{}, false
		}
		maxV = int(math.Ceil(b))
	}
	if minV < 1 || maxV > HoursPerWeekCap {
		return hoursSpan{}, false
	}
	span := hoursSpan{min: &minV, max: &maxV}
	if plus && hi == "" {
		span.max = nil
	}
	return span, true
}

// hoursFigure parses one figure, a decimal comma read as a point.
func hoursFigure(s string) (float64, bool) {
	f, err := strconv.ParseFloat(strings.Replace(s, ",", ".", 1), 64)
	return f, err == nil
}
