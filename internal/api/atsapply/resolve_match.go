package atsapply

import (
	"strconv"
	"strings"

	"github.com/strelov1/freehire/internal/ingest/applyform"
	"github.com/strelov1/freehire/internal/platform/regexp"
)

// Putting a stated answer onto the choices a field offers.

// firstTaken returns what f is filled with from the first stated answer it takes: the text itself
// where f offers no choice, else the platform value of the choice it names. An answer that is none
// of the choices says nothing about them (a LinkedIn URL for "Do you have a profile?"), so the next
// source is asked. Not for a choice about pay or place (asksToFit): there a salary or city that is
// none of the choices leaves only the candidate to say which fits this posting, and an answer
// recalled from another one must not stand in.
func firstTaken(f MergedField, answers map[string]string, keys []string) (string, bool) {
	f.Options = choices(f)
	firstOnly := len(f.Options) > 0 && asksToFit(questionText(f))
	for _, key := range keys {
		text := strings.TrimSpace(answers[key])
		if text == "" {
			continue
		}
		if value, ok := matchOption(f, text); ok {
			return value, true
		}
		if value, ok := matchNoticePeriod(f, text); ok {
			return value, true
		}
		if firstOnly {
			break
		}
	}
	return "", false
}

// matchOption resolves free text against a field's offered options, returning the platform
// value (not the label) of the option it matches case-insensitively. A field with no
// options takes the text verbatim. Shared by resolveOne and ResolveWithDrafting: an answer
// never uses an option the platform did not offer.
func matchOption(f MergedField, text string) (value string, ok bool) {
	text = strings.TrimSpace(text)
	if len(f.Options) == 0 {
		return text, true
	}
	for _, opt := range f.Options {
		if strings.EqualFold(strings.TrimSpace(opt.Label), text) {
			return opt.Value, true
		}
	}
	return "", false
}

// noticePeriodDays reads a notice period stated as a number of days, the shape the profile
// stores it in ("30 days", screeninganswers.Answers.AutofillFields).
var noticePeriodDays = regexp.MustCompile(`(?i)^\s*([0-9]+)\s*days?\s*$`)

// matchNoticePeriod matches a notice period of N days onto Manatal's notice-period select by
// the duration it submits (applyform.ManatalNoticePeriodValue): "0 days" is the option
// labelled "Immediately", which matchOption's label match cannot see. A count the select
// does not offer (14 days) matches nothing and parks — rounding would state another notice.
func matchNoticePeriod(f MergedField, text string) (string, bool) {
	if f.ID != applyform.ManatalNoticePeriodID {
		return "", false
	}
	m := noticePeriodDays.FindStringSubmatch(text)
	if m == nil {
		return "", false
	}
	days, err := strconv.Atoi(m[1])
	if err != nil {
		return "", false
	}
	want := applyform.ManatalNoticePeriodValue(days)
	for _, opt := range f.Options {
		if opt.Value == want {
			return want, true
		}
	}
	return "", false
}
