package atsapply

import "testing"

// What Lever serves, with status 404, at the form of a posting that is gone.
const leverGonePostingHTML = `<html><head><title>Not found –&nbsp;404 error</title></head><body>
<div class="error-message"><h2>Sorry, we couldn't find anything here</h2>
<p>The job posting you're looking for might have closed, or it has been removed. (404 error).</p></div>
</body></html>`

func TestClassifyUnscannableForm_LeverNotFoundPageIsAClosedPosting(t *testing.T) {
	for _, page := range []string{"https://jobs.lever.co/acme/abc/apply", "https://jobs.eu.lever.co/acme/abc/apply"} {
		if got := classifyUnscannableForm(page, leverGonePostingHTML); got != reasonPostingClosed {
			t.Errorf("classifyUnscannableForm(%s) = %q, want %q", page, got, reasonPostingClosed)
		}
	}
}

// Closing withdraws the application, so only Lever's own page on Lever's own host counts.
func TestClassifyUnscannableForm_LeverClosedTextElsewhereIsNotAClosure(t *testing.T) {
	cases := map[string]string{
		"https://careers.acme.example/jobs/1":  leverGonePostingHTML,
		"https://jobs.lever.co/acme/abc/apply": `<html><head><title>Acme - Engineer</title></head><body><p>This role might have closed, or it has been removed.</p></body></html>`,
		"https://jobs.lever.co/acme/def/apply": `<html><head><title>Not found</title></head><body>Try again later.</body></html>`,
	}
	for page, body := range cases {
		if got := classifyUnscannableForm(page, body); got == reasonPostingClosed {
			t.Errorf("classifyUnscannableForm(%s) = %q, want it not read as closed", page, got)
		}
	}
}
