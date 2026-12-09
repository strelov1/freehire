package atsapply

import "github.com/strelov1/freehire/internal/ingest/applyform"

// hearAboutTerms name the question about where the candidate found the job. Employers drop
// their own name into it ("How did you hear about Acme?"), so these match the asking. A
// follow-up ("If you selected Employee Referral ..., please specify") matches none of them.
var hearAboutTerms = []string{
	"how did you hear", "how did you find out", "how did you learn", "how did you first learn",
	"how did you discover",
	"where did you hear", "where did you learn about", "where did you find", "how you heard",
	"what brought you to", "how did you come across", "how did you find this",
	"como você conheceu", "como voce conheceu", "comment avez-vous connu", "wie sind Sie auf",
}

// hearAboutSources are offered options that are a job board IN GENERAL, in the words forms
// use. Only the generic words: a NAMED board ("Indeed", "Glassdoor", "LinkedIn") is not
// picked, because the candidate came through freehire and picking Indeed would say they
// saw it there. A substring of the folded label: the option is "Job Board (Indeed, LinkedIn,
// etc)" — generic in the front, which is what is matched.
var hearAboutSources = []string{"job board", "job portal", "job posting", "job site", "job website"}

// resolveHearAbout answers where the candidate found the job: a select takes the form's
// job-board option, else its "Other", else the employer's own website option; free text
// answers "Job board". One option of a kind, and nothing of a kind → false, so the question
// is left to the candidate. freehire.me is a job board, which is what makes this a fact
// rather than a story.
func resolveHearAbout(f MergedField, answers map[string]string) (ResolvedField, bool) {
	if !f.Required || !containsAnyTerm(f.Label, hearAboutTerms) {
		return ResolvedField{}, false
	}
	fill := func(value string) (ResolvedField, bool) {
		return ResolvedField{ID: f.ID, Kind: f.Kind, Multi: f.Multi, Value: value}, true
	}
	// The fixed answer is for free text only. An optionless select is not free text: Lever's
	// parser can keep a select with only an empty-valued placeholder, and "Job board" would be
	// written where no offered option has that value.
	if len(f.Options) == 0 {
		if f.Kind != "text" && f.Kind != "textarea" {
			return ResolvedField{}, false
		}
		return fill("Job board")
	}
	for _, pick := range []func(applyform.Option) bool{
		func(o applyform.Option) bool { return containsAnyTerm(o.Label, hearAboutSources) },
		func(o applyform.Option) bool { return foldOption(o.Label) == "other" },
		func(o applyform.Option) bool {
			return containsAnyTerm(o.Label, []string{"website", "career site", "career page"})
		},
	} {
		value, ok := soleOption(f.Options, pick)
		if ok {
			return fill(value)
		}
	}
	return ResolvedField{}, false
}

// soleOption returns the value of the one option matching pick, when exactly one does.
func soleOption(options []applyform.Option, pick func(applyform.Option) bool) (string, bool) {
	var value string
	matches := 0
	for _, opt := range options {
		if pick(opt) {
			value, matches = opt.Value, matches+1
		}
	}
	return value, matches == 1
}
