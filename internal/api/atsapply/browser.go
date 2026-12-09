package atsapply

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/chromedp/chromedp"

	"github.com/strelov1/freehire/internal/application/autoapply"
	"github.com/strelov1/freehire/internal/platform/browser"
)

// stealthAllocatorOptions are this package's launch options. The flags live in
// platform/browser so ingest and this package cannot drift apart on anti-bot fixes. They are
// a measured pair, not a claim of undetectability.
func stealthAllocatorOptions() []chromedp.ExecAllocatorOption {
	return browser.LaunchOptions()
}

// pageLoadTimeout bounds one navigation+render before falling back to classifyTimeout.
// Generous: an application form pulls in its own JS bundle and, on Greenhouse, a client-side
// render pass.
const pageLoadTimeout = 20 * time.Second

// classifyTimeout bounds the one follow-up HTML capture renderedHTML makes to classify why
// the known selector never appeared. It is ADDITIONAL to pageLoadTimeout, not carved out of
// it: a shortened selector wait misclassified fillable postings as unrecognized_form_layout
// under load.
const classifyTimeout = 10 * time.Second

// newBrowser starts one browser process for one attempt. Callers must call the returned
// cancel. Nothing is pooled across attempts, so no state (cookies, a half-filled form) leaks
// into the next.
func (c *Client) newBrowser(ctx context.Context) (context.Context, context.CancelFunc, error) {
	return newBrowserSession(ctx, c.allocatorOpts)
}

// newBrowserSession is newBrowser's body, free of *Client so PreviewClient can start a session
// the same way.
func newBrowserSession(ctx context.Context, allocatorOpts []chromedp.ExecAllocatorOption) (context.Context, context.CancelFunc, error) {
	allocCtx, cancelAlloc := chromedp.NewExecAllocator(ctx, allocatorOpts...)
	browserCtx, cancelBrowser := chromedp.NewContext(allocCtx)
	cancel := func() {
		cancelBrowser()
		cancelAlloc()
	}
	// Start the browser now, not lazily, so a launch failure surfaces here with a specific
	// error.
	if err := chromedp.Do(browserCtx); err != nil {
		cancel()
		return nil, nil, fmt.Errorf("start browser: %w", err)
	}
	return browserCtx, cancel, nil
}

// renderedHTML navigates to formURL, waits for readySelector (the application form, proof the
// client-side render pass that reveals fields like Greenhouse's `country` has run), and
// returns the rendered HTML.
//
// A posting the board has already closed is recognised as soon as the navigation lands,
// from where it landed (postingClosedURL), and returned as an *unscannableFormError without
// waiting for a form that will never render.
//
// If the probe's own pageLoadTimeout elapses, it spends up to classifyTimeout MORE capturing
// the current page and classifying it (classifyUnscannableForm), returning an
// *unscannableFormError. Any OTHER failure (DNS, connection refused, crashed tab) propagates
// as an ordinary error. Classification time is never carved out of the selector wait: an
// earlier cut did that and misclassified fillable postings as unrecognized_form_layout under
// load.
func renderedHTML(ctx context.Context, formURL, readySelector string) (string, error) {
	probeCtx, probeCancel := context.WithTimeout(ctx, pageLoadTimeout)
	var pageHTML string
	err := chromedp.Do(probeCtx, chromedp.Navigate(formURL))
	if err == nil {
		// A redirect is followed before Navigate returns, so the location is already final.
		landed, locErr := chromedp.Run(probeCtx, chromedp.Location())
		if locErr == nil && postingClosedURL(landed) {
			probeCancel()
			return "", &unscannableFormError{reason: reasonPostingClosed, pageURL: landed}
		}
		err = chromedp.Do(probeCtx, chromedp.WaitVisible(chromedp.ID(readySelector)))
	}
	if err == nil {
		pageHTML, err = chromedp.Run(probeCtx, chromedp.OuterHTML("html"))
	}
	// Checked before cancel: a context's Err() is not overwritten once Done closes, so this
	// tells the probe's own deadline apart from any other failure.
	probeTimedOut := errors.Is(probeCtx.Err(), context.DeadlineExceeded)
	probeCancel()
	if err == nil {
		return pageHTML, nil
	}
	if !probeTimedOut {
		return "", err
	}

	classifyCtx, classifyCancel := context.WithTimeout(ctx, classifyTimeout)
	defer classifyCancel()
	currentHTML, captureErr := chromedp.Run(classifyCtx, chromedp.OuterHTML("html"))
	if captureErr != nil {
		// Couldn't even capture the page's current state — the original probe error is
		// more informative than a failure from a follow-up call on a page that may have
		// navigated away or crashed.
		return "", err
	}
	// Best effort: the URL only names the page in the stored error and spots a late redirect
	// to a closed posting; the HTML alone still classifies the page if it is unavailable.
	currentURL, _ := chromedp.Run(classifyCtx, chromedp.Location())
	return "", &unscannableFormError{reason: classifyUnscannableForm(currentURL, currentHTML), pageURL: currentURL}
}

// unscannableFormReason classifies why a posting's application form could not be scanned.
type unscannableFormReason string

const (
	// reasonCaptchaProtected means the page's HTML carries a reCAPTCHA footprint — the
	// form is gated by a challenge this package cannot pass, regardless of whether its
	// layout would otherwise be recognized.
	reasonCaptchaProtected unscannableFormReason = "form_captcha_protected"
	// reasonPostingClosed means the board sent the browser away from the application form
	// to its "this job is no longer available" page: the posting was closed after it was
	// queued. Nothing on our side or a later attempt can change that.
	reasonPostingClosed unscannableFormReason = autoapply.ReasonJobClosed
	// reasonUnrecognizedLayout is the fallback: the known selector never appeared within
	// pageLoadTimeout, with neither a reCAPTCHA footprint nor a closed-posting redirect to
	// explain it. Every layout this package drives is the platform's own hosted form, so in
	// practice this is a page that rendered too slowly, and it is retried (see
	// unscannableFormResult) rather than parked.
	reasonUnrecognizedLayout unscannableFormReason = "unrecognized_form_layout"
)

// unscannableFormError is renderedHTML's classified outcome for a form it could not scan,
// distinct from a plain error so callers can tell its reasons apart (unscannableFormResult).
type unscannableFormError struct {
	reason unscannableFormReason
	// pageURL is where the browser was when the form was given up on, kept in the error so
	// the stored last_error names the page to look at.
	pageURL string
}

func (e *unscannableFormError) Error() string {
	if e.pageURL == "" {
		return fmt.Sprintf("application form not scannable: %s", e.reason)
	}
	return fmt.Sprintf("application form not scannable: %s (page %s)", e.reason, e.pageURL)
}

// classifyUnscannableForm inspects the page the browser was on (its URL and rendered HTML,
// captured after the known selector failed to appear within pageLoadTimeout) to tell a closed
// posting and a reCAPTCHA-gated form from a page that simply never showed the form. Pure, so
// fixture-testable like ScanForm.
//
// Narrow and named, matching resolve.go's "never guess" rule: only reCAPTCHA's own footprint
// counts as a challenge. A form gated by another vendor falls back to
// reasonUnrecognizedLayout and spends the retry budget before it gives up.
//
// The closed-posting check reads the page as well as the URL: Greenhouse answers a gone
// token with a redirect, but the location read after Navigate can miss it (the redirect
// lands during the selector wait), and then the captured page is the error page itself.
func classifyUnscannableForm(pageURL, pageHTML string) unscannableFormReason {
	// The page's own footprint is only evidence on Greenhouse's own hosts, the same ones
	// postingClosedURL accepts: on any other page (a Lever form that mentions a Greenhouse
	// board, say) the same shape is not a closure, and acting on it would withdraw a live
	// application. The URL branch keeps its own host check.
	if postingClosedURL(pageURL) || (greenhousePage(pageURL) && postingClosedPage(pageHTML)) {
		return reasonPostingClosed
	}
	if hasRecaptchaMarker(pageHTML) {
		return reasonCaptchaProtected
	}
	return reasonUnrecognizedLayout
}

// postingClosedURL reports whether pageURL is Greenhouse's answer to an embedded application
// form for a posting that no longer exists: the embed redirects
// /embed/job_app?for=<board>&token=<id> to /embed/job_board?for=<board>&error=true. Matched on
// the platform's own hosts only, so a careers site of the same shape is never mistaken for it.
func postingClosedURL(pageURL string) bool {
	u, err := url.Parse(pageURL)
	if err != nil {
		return false
	}
	gh := layouts["greenhouse"]
	host := u.Hostname()
	return (host == gh.host || host == gh.euHost) &&
		u.Path == "/embed/job_board" &&
		u.Query().Get("error") == "true"
}

// greenhousePage reports whether a page URL is on one of Greenhouse's hosted-form hosts,
// where its error page's footprint is evidence of a closed posting.
func greenhousePage(pageURL string) bool {
	u, err := url.Parse(pageURL)
	if err != nil {
		return false
	}
	gh := layouts["greenhouse"]
	host := u.Hostname()
	return host == gh.host || host == gh.euHost
}

// postingClosedPage reports whether rendered HTML is Greenhouse's own error page for a
// posting that no longer exists — what /embed/job_app?for=<board>&token=<id> becomes for a
// closed or unknown token, with or without the redirect postingClosedURL matches. It reads
// the page's own embedded data, which names the error URL whatever the browser's address bar
// says: the redirect can land during the selector wait, after renderedHTML's location read.
//
// Scoped to Greenhouse's embed path on purpose. The live error page is an empty React shell
// whose message is rendered client-side, so there is no sentence to match — and a bare
// "no longer available" is ordinary copy on careers pages, where a false positive would
// withdraw a live application the candidate approved.
func postingClosedPage(pageHTML string) bool {
	lower := strings.ToLower(pageHTML)
	return strings.Contains(lower, greenhouseEmbedPath+"?") && strings.Contains(lower, "error=true")
}

// greenhouseEmbedPath is the path prefix of Greenhouse's board page, the scope of the
// footprint postingClosedPage reads.
const greenhouseEmbedPath = "/embed/job_board"

// recaptchaChallengeFrames are the iframes Google injects for the image-grid challenge —
// the one part of reCAPTCHA that is only ever in the DOM because a human is being asked to
// solve something. Both URL shapes, classic and Enterprise.
var recaptchaChallengeFrames = []string{
	"recaptcha/api2/bframe",
	"recaptcha/enterprise/bframe",
}

// recaptchaInvisibleBadge is the "protected by reCAPTCHA" corner badge. An invisible,
// score-based reCAPTCHA renders it INSTEAD of asking anything, so it is the positive
// evidence that a page's reCAPTCHA is one nobody has to pass.
const recaptchaInvisibleBadge = "grecaptcha-badge"

// recaptchaWidgetMarkers is the footprint of a MOUNTED reCAPTCHA widget: the anchor iframe
// Google injects for the checkbox and the invisible badge alike. Both URL shapes.
//
// The widget's class name is deliberately NOT here: a CSS selector carries the same text
// (Lever's stylesheet ships `.g-recaptcha div` on every posting), so a class match parked
// pages with no reCAPTCHA at all. An iframe URL is only in the page text if the script put it
// there.
var recaptchaWidgetMarkers = []string{
	"recaptcha/api2/anchor",
	"recaptcha/enterprise/anchor",
}

// hasRecaptchaMarker reports whether pageHTML carries a reCAPTCHA CHALLENGE a candidate
// would have to pass, not merely a loaded reCAPTCHA. Every vanilla job-boards.greenhouse.io
// posting ships an invisible, score-based reCAPTCHA Enterprise, so a bare "recaptcha" match
// would park the one provider this package can fill. What separates the cases:
//
//   - a bframe iframe is the image-grid challenge itself, decisive on its own;
//   - otherwise the corner badge means the invisible kind, which asks nothing;
//   - otherwise a mounted widget with no badge is a checkbox the candidate must tick.
//
// A page gated by a different vendor's challenge never shows the form selector, so it still
// parks as reasonUnrecognizedLayout.
func hasRecaptchaMarker(pageHTML string) bool {
	lower := strings.ToLower(pageHTML)
	if containsAny(lower, recaptchaChallengeFrames) {
		return true
	}
	if strings.Contains(lower, recaptchaInvisibleBadge) {
		return false
	}
	return containsAny(lower, recaptchaWidgetMarkers)
}

// containsAny reports whether s contains any of markers. Literal scans beat one regexp
// alternation on a page-sized string, and this runs on every scanned posting.
func containsAny(s string, markers []string) bool {
	for _, marker := range markers {
		if strings.Contains(s, marker) {
			return true
		}
	}
	return false
}
