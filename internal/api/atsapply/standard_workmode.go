package atsapply

import (
	"slices"
	"strings"

	"github.com/strelov1/freehire/internal/platform/regexp"
)

// willingnessCue matches a question about whether they will work some way, as against what they
// have done or know ("Have you worked on-site before?").
var willingnessCue = regexp.MustCompile(`(?i)\b(?:(?:are|would) you (?:[\p{L}']+ ){0,3}?` +
	`(?:able|willing|open|comfortable|happy|available|prepared|ok|okay|fine|interested)|` +
	`(?:can|will|would|could) you|do you (?:[\p{L}']+ )?(?:agree|accept|acknowledge|commit|confirm)|` +
	`is (?:this|that) (?:a good fit|ok|okay|fine|acceptable|something you)|does (?:this|that) work for you)\b`)

// notWillingness marks a question about their past, skills or needs, or one where "Yes" says
// the opposite ("Would you have any issue working on-site?"). No preference answers these.
var notWillingness = regexp.MustCompile(`(?i)\b(?:issues?|problems?|concerns?|difficult(?:y|ies)|need(?:s|ed)?|` +
	`accommodations?|instead|experienced?|proficien\w*|worked|using)\b`)

// notAboutPlace are the uses of "office" and "hybrid" that say nothing about where the
// candidate would work: a program, a job or department, their own room, a kind of cloud.
var notAboutPlace = regexp.MustCompile(`(?i)\b(?:(?:microsoft|ms|libre|open)[ -]?office|office[ -]?365|` +
	`office (?:suite|software|tools|applications?|products?|package|hours|manager|management|administration)|` +
	`(?:back|front|home|post)[ -]office|hybrid[ -](?:cloud|infrastructure|architecture|mobile|apps?))\b`)

// officeWord matches the word itself, not "officer" or "official".
var officeWord = regexp.MustCompile(`(?i)\boffices?\b`)

// residencyTerms mark a relocation question that also asks where the candidate lives now
// ("Are you based in Munich or willing to relocate?"): a "No" would then claim they are not
// based there, which no preference states.
var residencyTerms = []string{"based", "reside", "resides", "residing", "resident", "location", "located", "live", "living", "local"}

// resolveWorkMode answers a relocation or on-site question from the job-search profile's
// explicit preferences (screening_answers.willing_to_relocate; location_preferences.
// work_modes), and only a plain Yes/No one:
//
//   - relocation: the candidate's own stated willingness, unless the question also asks
//     where they live;
//   - on-site / hybrid: "No" when the accepted modes exclude both, "Yes" when they include
//     the asked mode — unless the question fixes a schedule ("3 days a week"), which an
//     accepted mode does not commit the candidate to.
//
// No preference stated parks, as before. "Comfortable working remotely?" is not an on-site
// question and is left alone.
func resolveWorkMode(f MergedField, answers map[string]string) (ResolvedField, bool) {
	if !f.Required {
		return ResolvedField{}, false
	}
	yes, no, ok := plainYesNo(f)
	if !ok {
		return ResolvedField{}, false
	}
	fill := func(value string) (ResolvedField, bool) {
		return ResolvedField{ID: f.ID, Kind: f.Kind, Multi: f.Multi, Value: value}, true
	}
	label := strings.ToLower(f.Label)
	// Assistance, a status or a need is not willingness: "Do you require relocation
	// assistance?" answered Yes claims the candidate is asking the employer to fund a move.
	if strings.Contains(label, "relocat") && !containsAnyWholePhrase(f.Label, residencyTerms) &&
		!containsAnyTerm(label, []string{"commut", "assist", "status", "need", "require"}) {
		// The screening answer first (the candidate's own yes/no for application forms, and one
		// they can withdraw); an OPEN job-search preference states "yes" when they gave none.
		// It never states "no": a closed flag with no destinations chosen is not a refusal.
		switch strings.ToLower(strings.TrimSpace(answers["willing_to_relocate"])) {
		case "yes":
			return fill(yes)
		case "no":
			return fill(no)
		}
		if strings.EqualFold(strings.TrimSpace(answers["relocation_open"]), "yes") {
			return fill(yes)
		}
		return ResolvedField{}, false
	}

	// A preference answers only what they will do, and only where the words name a place of work:
	// anything else parks, as a work-mode question nothing states an answer to.
	if !willingnessCue.MatchString(f.Label) || notWillingness.MatchString(f.Label) {
		return ResolvedField{}, false
	}
	place := notAboutPlace.ReplaceAllString(label, " ")
	asksOnsite := containsAnyTerm(place, placeTerms) || officeWord.MatchString(place)
	// A split week ("4 days from the office and 1 day per week from home") is a hybrid ask
	// without the word.
	asksHybrid := strings.Contains(place, "hybrid") || (asksOnsite && strings.Contains(label, "home"))
	if !asksHybrid && !asksOnsite {
		return ResolvedField{}, false
	}
	var modes []string
	for mode := range strings.SplitSeq(answers["work_modes"], ",") {
		if mode = foldOption(mode); mode != "" {
			modes = append(modes, mode)
		}
	}
	if len(modes) == 0 {
		return ResolvedField{}, false
	}
	accepted := func(mode string) bool { return slices.Contains(modes, mode) }
	// Relocation, commuting or travel beside the mode: a mode preference states none of them, so
	// even the refusal parks — "No" to "willing to relocate or commute" would refuse the
	// relocation.
	if containsAnyTerm(label, []string{"relocat", "commut", "travel", "transport"}) {
		return ResolvedField{}, false
	}
	// The accepted modes are an explicit closed list (remote | hybrid | onsite): a mode not
	// on it is declined outright — a schedule or a named place makes no difference, the
	// candidate does not accept the mode at all.
	if (!asksOnsite || !accepted("onsite")) && (!asksHybrid || !accepted("hybrid")) {
		// An office ask a hybrid-accepting candidate could satisfy either way is not declined:
		// "2 days from the office" may be the very hybrid they accept. Only a plainly
		// full-time on-site ask is a refusal.
		if accepted("hybrid") && asksOnsite && !strings.Contains(label, "hybrid") &&
			!containsAnyTerm(label, []string{"fully", "100%", "full-time", "no remote", "not remote", "every day"}) {
			return ResolvedField{}, false
		}
		return fill(no)
	}
	// A "Yes" commits to more than the mode when the question also fixes a schedule ("3 days a
	// week", "the listed schedule"), names a place or the employer ("on-site in Fort Worth,
	// Texas"; any capitalised word that is not sentence-initial), or points at the job
	// description: accepting on-site says nothing about any of that.
	if containsAnyTerm(label, append(slices.Clone(scheduleTerms), "job description", "the listed")) || hasProperNoun(f.Label) {
		return ResolvedField{}, false
	}
	return fill(yes)
}

// scheduleTerms fix how often, or when, the candidate would be on site.
var scheduleTerms = []string{"days a week", "days per week", "days each week", "days from the", "day a week",
	"times a week", "days a month", "mondays", "tuesdays", "wednesdays", "thursdays", "fridays", "mon,", "tue",
	"schedule", "a minimum of", "at least"}

// hasProperNoun reports whether text carries a capitalised word that is not the first word
// of a sentence: a named place or employer ("in Fort Worth, Texas", "at our Miami office",
// "the Awin office"). The first word of a sentence is capitalised whatever it is, and so is
// a lone "I".
func hasProperNoun(text string) bool {
	sentenceStart := true
	for _, raw := range strings.Fields(text) {
		word := strings.Trim(raw, ",.;:!?'\"()")
		if sentenceStart || word == "I" {
			sentenceStart = isSentenceEnd(raw)
			continue
		}
		if len(word) >= 3 && word[0] >= 'A' && word[0] <= 'Z' && !strings.ContainsAny(word[1:], "ABCDEFGHIJKLMNOPQRSTUVWXYZ") {
			return true
		}
		sentenceStart = isSentenceEnd(raw)
	}
	return false
}

// isSentenceEnd reports whether a word ends a sentence, so the next one is sentence-initial.
func isSentenceEnd(word string) bool {
	return strings.HasSuffix(word, ".") || strings.HasSuffix(word, "!") || strings.HasSuffix(word, "?") || strings.HasSuffix(word, ":")
}
