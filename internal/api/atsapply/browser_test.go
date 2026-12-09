package atsapply

import (
	"strings"
	"testing"

	"github.com/strelov1/freehire/internal/application/autoapply"
)

// A trimmed stand-in for the real white-label custom-domain page a live verification run
// found (careers.godaddy) — a form with none of the vanilla template's ids, gated by a
// reCAPTCHA Enterprise widget.
const whitelabelFormWithRecaptchaHTML = `
<html><body>
<form id="form_2_3">
  <input id="form_first_name_2_3_0" name="first_name" type="text" required>
</form>
<iframe title="reCAPTCHA" src="https://www.recaptcha.net/recaptcha/enterprise/anchor?k=abc"></iframe>
</body></html>
`

// A page whose form layout simply does not match the known selector, with no CAPTCHA
// footprint at all — the "we genuinely don't recognize this" fallback case.
const whitelabelFormWithoutRecaptchaHTML = `
<html><body>
<form id="form_2_3">
  <input id="form_first_name_2_3_0" name="first_name" type="text" required>
</form>
</body></html>
`

// What EVERY vanilla job-boards.greenhouse.io posting actually renders, reduced from the
// live DOM of three postings (garnerhealth 6181651004, exadelinc 6141005004, nimblegravity
// 4721959005) as a headless Chrome on the production host saw them on 2026-09-08. All
// three were byte-for-byte alike in every part reproduced here.
//
// This is score-based, INVISIBLE reCAPTCHA Enterprise, and every piece below is why a
// cheaper test than this one is worthless:
//
//   - grecaptcha-badge — the "protected by reCAPTCHA" corner badge, which is what an
//     invisible reCAPTCHA renders INSTEAD of asking anything.
//   - an enterprise/ANCHOR iframe — present even though nothing is being asked. An
//     invisible reCAPTCHA still mounts one, so "a widget exists" cannot mean "a challenge
//     is being posed"; only a bframe (the image-grid iframe) means that, and none of the
//     three postings had one.
//   - g-recaptcha-RESPONSE, the hidden token field. Its name CONTAINS "g-recaptcha", so a
//     substring test for the widget class matches every page that merely loads reCAPTCHA.
//
// None of it gates reading or filling the form: a live probe found #application-form
// visible on these very pages in 0.8-1.7s from the production host. Treating it as a
// challenge parked every Greenhouse attempt in production — 5 of the 10 entries the queue
// had ever held — while the package's own hand-written fixtures, carrying none of this,
// stayed green.
const greenhouseInvisibleRecaptchaHTML = `
<html><body>
<form id="application-form">
  <input id="first_name" name="first_name" type="text" required>
</form>
<textarea id="g-recaptcha-response-100000" name="g-recaptcha-response" class="g-recaptcha-response"></textarea>
<div class="grecaptcha-error"></div>
<div class="grecaptcha-badge" data-style="bottomright" style="position: fixed; right: -186px;">
  <div class="grecaptcha-logo">
    <iframe title="reCAPTCHA" role="presentation" src="https://www.recaptcha.net/recaptcha/enterprise/anchor?ar=1&amp;k=6LfmcbcpAAAAAChNTbhUShzUOAMj_wY9LQIvLFX0&amp;size=invisible"></iframe>
  </div>
</div>
<script src="https://www.recaptcha.net/recaptcha/enterprise.js?render=6LfmcbcpAAAAAChNTbhUShzUOAMj_wY9LQIvLFX0"></script>
</body></html>
`

func TestClassifyUnscannableForm_RecaptchaFootprintWins(t *testing.T) {
	if got := classifyUnscannableForm(formPageURL, whitelabelFormWithRecaptchaHTML); got != reasonCaptchaProtected {
		t.Errorf("classifyUnscannableForm = %q, want %q", got, reasonCaptchaProtected)
	}
}

func TestClassifyUnscannableForm_FallsBackToUnrecognizedLayout(t *testing.T) {
	if got := classifyUnscannableForm(formPageURL, whitelabelFormWithoutRecaptchaHTML); got != reasonUnrecognizedLayout {
		t.Errorf("classifyUnscannableForm = %q, want %q", got, reasonUnrecognizedLayout)
	}
}

func TestClassifyUnscannableForm_VanillaFormFixtureIsNotMisclassifiedAsCaptcha(t *testing.T) {
	// Regression guard: the package's own vanilla-template fixture (domscan_test.go) must
	// never trip the reCAPTCHA marker — this classifier only ever runs on a page whose
	// known selector was NOT found, but a false-positive marker here would still be a bug
	// worth catching directly.
	if got := classifyUnscannableForm(formPageURL, greenhouseFixtureHTML); got != reasonUnrecognizedLayout {
		t.Errorf("classifyUnscannableForm(vanilla fixture) = %q, want %q (no recaptcha marker present)", got, reasonUnrecognizedLayout)
	}
}

// formPageURL is the address renderedHTML opens for a Greenhouse posting, still the page's
// address when the form simply never rendered.
const formPageURL = "https://job-boards.greenhouse.io/embed/job_app?for=samsara&token=8223645"

func TestClassifyUnscannableForm_ClosedPostingRedirectWins(t *testing.T) {
	closed := "https://job-boards.greenhouse.io/embed/job_board?for=spacex&error=true"
	if got := classifyUnscannableForm(closed, whitelabelFormWithRecaptchaHTML); got != reasonPostingClosed {
		t.Errorf("classifyUnscannableForm(closed redirect) = %q, want %q", got, reasonPostingClosed)
	}
}

func TestPostingClosedURL(t *testing.T) {
	cases := []struct {
		url  string
		want bool
	}{
		{"https://job-boards.greenhouse.io/embed/job_board?for=spacex&error=true", true},
		{"https://job-boards.eu.greenhouse.io/embed/job_board?for=ocadogroup&error=true", true},
		// The board's listing itself, reached without an error, is not a closed posting.
		{"https://job-boards.greenhouse.io/embed/job_board?for=spacex", false},
		// The form page the probe opens.
		{formPageURL, false},
		// Only the platform's own hosts: a careers site of the same shape is not Greenhouse.
		{"https://careers.example.com/embed/job_board?for=spacex&error=true", false},
		{"", false},
		{"://not a url", false},
	}
	for _, tc := range cases {
		if got := postingClosedURL(tc.url); got != tc.want {
			t.Errorf("postingClosedURL(%q) = %v, want %v", tc.url, got, tc.want)
		}
	}
}

func TestUnscannableFormError_NamesThePage(t *testing.T) {
	err := &unscannableFormError{reason: reasonUnrecognizedLayout, pageURL: formPageURL}
	if !strings.Contains(err.Error(), formPageURL) {
		t.Errorf("Error() = %q, want it to name the page %q", err.Error(), formPageURL)
	}
}

func TestHasRecaptchaMarker_CaseInsensitive(t *testing.T) {
	if !hasRecaptchaMarker(`<iframe title="reCAPTCHA" src="https://WWW.RECAPTCHA.NET/RECAPTCHA/ENTERPRISE/ANCHOR?k=abc"></iframe>`) {
		t.Error("hasRecaptchaMarker = false, want true for a differently-cased challenge iframe")
	}
	if hasRecaptchaMarker(`<form id="application-form"></form>`) {
		t.Error("hasRecaptchaMarker = true, want false for an ordinary form")
	}
}

// The bug this whole distinction exists to prevent: every vanilla Greenhouse posting loads
// an invisible, score-based reCAPTCHA, so a marker that fires on the mere PRESENCE of the
// word parks the one provider this package can actually fill.
func TestHasRecaptchaMarker_InvisibleEnterpriseIsNotAChallenge(t *testing.T) {
	if hasRecaptchaMarker(greenhouseInvisibleRecaptchaHTML) {
		t.Error("hasRecaptchaMarker = true for a live vanilla Greenhouse page, want false — " +
			"an invisible score-based reCAPTCHA renders no widget and gates nothing")
	}
}

// The other half of the same distinction, stated on its own so a marker narrowed into
// uselessness fails here rather than silently letting a real challenge through.
func TestHasRecaptchaMarker_RenderedChallengeWidgetIsAChallenge(t *testing.T) {
	if !hasRecaptchaMarker(whitelabelFormWithRecaptchaHTML) {
		t.Error("hasRecaptchaMarker = false for a rendered reCAPTCHA anchor iframe, want true")
	}
	// A bare `<div class="g-recaptcha">` with no iframe is deliberately NOT a challenge.
	// At that point the script has not run and nothing is being asked; once it does, it
	// mounts the anchor iframe above. Matching the class instead is what read Lever's own
	// stylesheet as a captcha and parked a real application — see
	// TestHasRecaptchaMarker_AStylesheetRuleIsNotAChallenge.
	//
	// The trade is deliberate and asymmetric: a missed challenge costs one unconfirmed
	// submission, which is already a distinct, non-retried outcome. A false one costs the
	// candidate an application they had approved, silently, forever.
	if hasRecaptchaMarker(`<div class="g-recaptcha" data-sitekey="abc"></div>`) {
		t.Error("hasRecaptchaMarker = true for a widget the script has not mounted yet, want false")
	}
}

// A CSS rule that STYLES a reCAPTCHA widget is not a widget.
//
// Verbatim from the live DOM of jobs.lever.co/jobgether/08a82436-.../apply, 2026-09-09 —
// the same page a live capture found carries no bframe, no badge and no anchor iframe:
// nothing of reCAPTCHA is on it at all except this one stylesheet line.
//
// It parked a real, fully-resolved application the candidate had already approved. The
// marker looked for the widget's class with a delimiter attached, on the reasoning that
// `g-recaptcha-response` (the hidden token field) must not match — but a CSS selector
// carries a delimiter too. Reading a class name out of page text cannot tell a rule that
// styles an element from the element.
const leverStylesheetMentioningRecaptchaHTML = `
<html><head><style>
.page-full-width {width: 100%;}
.page-centered,.g-recaptcha div,.h-captcha-spacing {display: block; margin: 0 auto;}
</style></head><body>
<form id="application-form">
  <input type="text" name="name" required>
</form>
</body></html>
`

func TestHasRecaptchaMarker_AStylesheetRuleIsNotAChallenge(t *testing.T) {
	if hasRecaptchaMarker(leverStylesheetMentioningRecaptchaHTML) {
		t.Error("hasRecaptchaMarker = true for a page whose only mention of reCAPTCHA is a CSS rule, " +
			"want false — it carries no widget, no badge and no challenge iframe")
	}
}

// The redirect is not the only way Greenhouse answers a closed posting. Measured 2026-12-08
// against /embed/job_board?for=<board>&error=true: the page carries the board's own
// embedded data naming the error and no form element at all. Reduced from that capture;
// the board name varies, the URL's `error=true` does not.
const greenhouseBoardErrorPageHTML = `
<html><head><link rel="canonical" href="http://job-boards.greenhouse.io/embed/job_board?for=spacex&amp;error=true"/></head>
<body><div id="app"></div>
<script>window.__INITIAL_DATA__ = {"board":{"name":"spacex"},"url":"http://job-boards.greenhouse.io/embed/job_board?for=spacex\u0026error=true"};</script>
</body></html>
`

func TestClassifyUnscannableForm_BoardErrorPageIsAClosedPosting(t *testing.T) {
	// The browser stayed on the job_app URL it was sent to (no observable redirect, or the
	// location read failed), but the page it rendered is the board's error page.
	got := classifyUnscannableForm(formPageURL, greenhouseBoardErrorPageHTML)
	if got != reasonPostingClosed {
		t.Errorf("classifyUnscannableForm(board error page) = %q, want %q", got, reasonPostingClosed)
	}
}

func TestClassifyUnscannableForm_AFormThatNeverRenderedIsUnrecognizedLayout(t *testing.T) {
	// A live vanilla posting whose client-side render had not finished: the shell is there,
	// the form is not. Neither closed nor captcha-gated: a transient error the runner retries.
	const shell = `<html><head><link rel="stylesheet" href="https://job-boards.cdn.greenhouse.io/assets/app.css"></head>
<body><div id="app"></div><script type="module" async src="https://job-boards.cdn.greenhouse.io/assets/app.js"></script></body></html>`
	got := classifyUnscannableForm(formPageURL, shell)
	if got != reasonUnrecognizedLayout {
		t.Errorf("classifyUnscannableForm(unrendered vanilla shell) = %q, want %q", got, reasonUnrecognizedLayout)
	}
}

// The error page's footprint is evidence only on Greenhouse's own hosts: a non-Greenhouse
// page that merely contains the same text must not be read as a closure, or a live
// application gets withdrawn.
func TestClassifyUnscannableForm_ClosedFootprintOnAnotherHostIsNotAClosure(t *testing.T) {
	page := `<html><body><script>{"board":"acme","links":{"job_board":"/embed/job_board?for=acme&error=true"}}</script></body></html>`
	for _, url := range []string{
		"https://jobs.lever.co/acme/abc?greenhouse=/embed/job_board?for=x&error=true",
		"https://job-boards.greenhouse.io.example.com/embed/job_board?for=acme&error=true",
	} {
		if got := classifyUnscannableForm(url, page); got != reasonUnrecognizedLayout {
			t.Errorf("classifyUnscannableForm(%q) = %q, want %q: not a Greenhouse host", url, got, reasonUnrecognizedLayout)
		}
	}
}

func TestPostingClosedPage(t *testing.T) {
	cases := []struct {
		name, html string
		want       bool
	}{
		{"board error page", greenhouseBoardErrorPageHTML, true},
		// Measured: the live error page is an empty React shell whose message is rendered
		// client-side, so no human-readable sentence is on the wire at all. Text is therefore
		// not a footprint — a bare "no longer available" must never withdraw a live attempt.
		{"bare sentence, no embed data", `<html><body><h1>The job you are looking for is no longer available.</h1></body></html>`, false},
		{"vanilla form", greenhouseFixtureHTML, false},
		{"unrendered shell", `<html><body><div id="app"></div></body></html>`, false},
		{"an empty board listing is not a closed posting", `<script>window.__INITIAL_DATA__ = {"board":{"name":"acme"},"url":"http://job-boards.greenhouse.io/embed/job_board?for=acme"};</script>`, false},
		{"a live job_app page naming its board", `<link rel="canonical" href="https://job-boards.greenhouse.io/embed/job_app?for=acme&amp;token=1"/>`, false},
	}
	for _, tc := range cases {
		if got := postingClosedPage(tc.html); got != tc.want {
			t.Errorf("%s: postingClosedPage = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestUnscannableFormResult_ClosedPostingWithdrawsInsteadOfParking(t *testing.T) {
	result, handled := unscannableFormResult(&unscannableFormError{reason: reasonPostingClosed, pageURL: formPageURL})
	if !handled {
		t.Fatal("unscannableFormResult(posting_closed) handled = false, want true")
	}
	if result.Status != autoapply.StatusJobClosed {
		t.Errorf("status = %q, want %q", result.Status, autoapply.StatusJobClosed)
	}
}
