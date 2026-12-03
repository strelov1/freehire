package emailnotify

import (
	"context"
	"errors"
	"html/template"
	"strconv"
	"strings"
	"testing"

	"github.com/strelov1/freehire/internal/engage/emailprefs"
	"github.com/strelov1/freehire/internal/engage/notify"
)

// fakeSender captures what the notifier hands to the transport, so a test can
// assert the SES call arguments without touching AWS.
type fakeSender struct {
	from, to, subject, html, text string
	group                         emailprefs.Group
	unsubscribeURL                string
	calls                         int
	err                           error
}

// digestUserID is whose digest every sample here is. Any positive id will do; the
// token is only required to be mintable.
const digestUserID int64 = 7

func (s *fakeSender) Send(_ context.Context, m Message) error {
	s.calls++
	s.from, s.to, s.subject, s.html, s.text = m.From, m.To, m.Subject, m.HTML, m.Text
	s.group, s.unsubscribeURL = m.Group, m.UnsubscribeURL
	return s.err
}

// testLinks signs the unsubscribe URLs the digest carries. The secret only has to
// clear emailprefs' length floor.
func testLinks() *emailprefs.Links {
	return emailprefs.NewLinks("notifier-test-secret-padded-to-32b", "https://freehire.me")
}

// testUnsubscribeURL is what testLinks mints for the digest sample, so a render
// call outside Send can be handed the same string production would build.
func testUnsubscribeURL(t *testing.T) string {
	t.Helper()
	u, err := testLinks().For(digestUserID, emailprefs.GroupAlerts)
	if err != nil {
		t.Fatalf("minting the unsubscribe link: %v", err)
	}
	return u
}

func digest() notify.Digest {
	return notify.Digest{
		SavedSearchName: "Go & <remote>",
		Total:           3,
		Jobs: []notify.DigestJob{
			{Title: "Go Dev <x>", Company: "Acme", Slug: "go-dev-acme",
				SalaryMin: 130000, SalaryMax: 170000, SalaryCurrency: "USD", SalaryPeriod: "year"},
			{Title: "Rustacean", Company: "", Slug: "rustacean-foo"},
		},
	}
}

// mustRender is render with the test's own failure handling: the sample digests
// here are valid, so a render error is a bug in the notifier, not the sample.
func mustRender(t *testing.T, n *Notifier, m notify.Message, unsubscribeURL string) renderedEmail {
	t.Helper()
	e, err := n.render(m, unsubscribeURL)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	return e
}

func TestNotifier_RenderSubject(t *testing.T) {
	n := NewNotifier(&fakeSender{}, "notifications@freehire.me", "https://freehire.me/", testLinks())

	got := mustRender(t, n, msgOf(digest()), testUnsubscribeURL(t))
	if want := `3 new jobs for "Go & <remote>"`; got.subject != want {
		t.Errorf("subject = %q, want %q", got.subject, want)
	}

	one := mustRender(t, n, msgOf(notify.Digest{SavedSearchName: "x", Total: 1, Jobs: []notify.DigestJob{{Title: "A", Slug: "a"}}}), testUnsubscribeURL(t))
	if want := `1 new job for "x"`; one.subject != want {
		t.Errorf("singular subject = %q, want %q", one.subject, want)
	}
}

func TestNotifier_RenderHTML(t *testing.T) {
	n := NewNotifier(&fakeSender{}, "notifications@freehire.me", "https://freehire.me/", testLinks())
	got := mustRender(t, n, msgOf(digest()), testUnsubscribeURL(t)).html

	// The saved-search name and a hostile title are auto-escaped by html/template.
	if !strings.Contains(got, "Go &amp; &lt;remote&gt;") {
		t.Errorf("saved-search name not escaped: %q", got)
	}
	if !strings.Contains(got, "Go Dev &lt;x&gt;") {
		t.Errorf("job title not escaped: %q", got)
	}
	if strings.Contains(got, "<x>") {
		t.Errorf("raw unescaped title leaked into HTML: %q", got)
	}
	// Each job links through the click redirect, counted as an email click.
	if !strings.Contains(got, "https://freehire.me/api/v1/go/go-dev-acme?src=email") {
		t.Errorf("missing job link: %q", got)
	}
	// Company + salary render for the first job.
	if !strings.Contains(got, "Acme") || !strings.Contains(got, "$130K—$170K / year") {
		t.Errorf("missing company/salary: %q", got)
	}
	// Total 3 but only 2 listed → an "and 1 more" tail linking to the alerts page.
	if !strings.Contains(got, "1 more") {
		t.Errorf("missing overflow tail: %q", got)
	}
	if !strings.Contains(got, "https://freehire.me/my/notifications") {
		t.Errorf("missing manage-alerts footer link: %q", got)
	}
}

func TestNotifier_RenderTextAlternative(t *testing.T) {
	n := NewNotifier(&fakeSender{}, "notifications@freehire.me", "https://freehire.me", testLinks())
	got := mustRender(t, n, msgOf(digest()), testUnsubscribeURL(t)).text

	// The text alternative carries the same content in plain form (unescaped).
	if !strings.Contains(got, "Go Dev <x>") {
		t.Errorf("text should carry the raw title: %q", got)
	}
	if !strings.Contains(got, "Acme") || !strings.Contains(got, "$130K—$170K / year") {
		t.Errorf("text missing company/salary: %q", got)
	}
	if !strings.Contains(got, "https://freehire.me/api/v1/go/go-dev-acme?src=email") {
		t.Errorf("text missing job link: %q", got)
	}
	if !strings.Contains(got, "1 more") {
		t.Errorf("text missing overflow tail: %q", got)
	}
}

func TestNotifier_Send(t *testing.T) {
	fs := &fakeSender{}
	n := NewNotifier(fs, "notifications@freehire.me", "https://freehire.me", testLinks())

	err := n.Send(context.Background(), notify.ChannelEmail, "user@acme.com", msgOf(digest()))
	if err != nil {
		t.Fatalf("Send: %v", err)
	}
	if fs.calls != 1 {
		t.Fatalf("sender calls = %d, want 1", fs.calls)
	}
	// From carries a display name over the configured address — see emailnotify.From.
	if !strings.Contains(fs.from, "notifications@freehire.me") || !strings.Contains(fs.from, "freehire") {
		t.Errorf("from = %q, want the configured address behind a readable name", fs.from)
	}
	if fs.to != "user@acme.com" {
		t.Errorf("to = %q, want the subscriber's address", fs.to)
	}
	if !strings.HasPrefix(fs.subject, "3 new jobs for") {
		t.Errorf("subject = %q", fs.subject)
	}
	if fs.html == "" || fs.text == "" {
		t.Errorf("both html and text bodies must be set (html=%d bytes, text=%d bytes)", len(fs.html), len(fs.text))
	}
}

func TestNotifier_SendPropagatesError(t *testing.T) {
	fs := &fakeSender{err: errors.New("ses throttled")}
	n := NewNotifier(fs, "notifications@freehire.me", "https://freehire.me", testLinks())

	if err := n.Send(context.Background(), notify.ChannelEmail, "user@acme.com", msgOf(digest())); err == nil {
		t.Error("Send should propagate the sender error so the delivery retries")
	}
}

// --- listing bound and the "view all" destination --------------------------

// bigDigest is a digest of n matched jobs, all recorded — the shape the engine
// now hands over once the snapshot stopped being truncated by the mail's cap.
func bigDigest(n int, notificationID int64) notify.Digest {
	d := notify.Digest{SavedSearchName: "Go", Total: n, NotificationID: notificationID}
	for i := range n {
		d.Jobs = append(d.Jobs, notify.DigestJob{Title: "Job", Company: "Acme", Slug: "job-" + strconv.Itoa(i)})
	}
	return d
}

func TestNotifier_ListsAtMostTenJobs(t *testing.T) {
	n := NewNotifier(&fakeSender{}, "notifications@freehire.me", "https://freehire.me", testLinks())
	got := mustRender(t, n, msgOf(bigDigest(67, 42)), testUnsubscribeURL(t))

	if c := strings.Count(got.html, "/api/v1/go/job-"); c != notify.ListLimit {
		t.Errorf("HTML lists %d jobs, want %d", c, notify.ListLimit)
	}
	if c := strings.Count(got.text, "/api/v1/go/job-"); c != notify.ListLimit {
		t.Errorf("text lists %d jobs, want %d", c, notify.ListLimit)
	}
	if !strings.Contains(got.html, "57 more") || !strings.Contains(got.text, "57 more") {
		t.Errorf("missing the 57-more tail:\nhtml=%s\ntext=%s", got.html, got.text)
	}
	if want := `67 new jobs for "Go"`; got.subject != want {
		t.Errorf("subject = %q, want %q — the count is the news, only the body is bounded", got.subject, want)
	}
}

func TestNotifier_TailLinksToTheDigestsOwnPage(t *testing.T) {
	n := NewNotifier(&fakeSender{}, "notifications@freehire.me", "https://freehire.me", testLinks())
	got := mustRender(t, n, msgOf(bigDigest(67, 42)), testUnsubscribeURL(t))

	const want = "https://freehire.me/my/notifications/42/jobs?utm_source=email"
	if !strings.Contains(got.html, want) {
		t.Errorf("HTML tail does not link to %q: %s", want, got.html)
	}
	if !strings.Contains(got.text, want) {
		t.Errorf("text tail does not link to %q: %s", want, got.text)
	}
}

func TestNotifier_TailFallsBackWithoutANotificationID(t *testing.T) {
	n := NewNotifier(&fakeSender{}, "notifications@freehire.me", "https://freehire.me", testLinks())
	got := mustRender(t, n, msgOf(bigDigest(67, 0)), testUnsubscribeURL(t))

	if strings.Contains(got.html, "/my/notifications/0/jobs") {
		t.Errorf("a zero notification id must not be rendered as a URL: %s", got.html)
	}
	if !strings.Contains(got.html, "https://freehire.me/my/notifications") {
		t.Errorf("missing the fallback destination: %s", got.html)
	}
	if !strings.Contains(got.text, "57 more") {
		t.Errorf("the tail must still render without an id: %s", got.text)
	}
}

// A digest that counts more than it carries cannot send the reader to its own
// page — that page lists only the recorded snapshot. The tail leads to the saved
// search's live results instead.
func TestNotifier_OverflowedTailLinksToTheSavedSearch(t *testing.T) {
	n := NewNotifier(&fakeSender{}, "notifications@freehire.me", "https://freehire.me", testLinks())
	d := bigDigest(67, 42)
	d.Total = 600
	d.SearchQuery = "seniority=senior"
	got := mustRender(t, n, msgOf(d), testUnsubscribeURL(t))

	const want = "https://freehire.me/jobs?seniority=senior&utm_source=email&utm_medium=email"
	if !strings.Contains(got.text, "+ 590 more at "+want) {
		t.Errorf("text tail does not link to %q: %s", want, got.text)
	}
	if !strings.Contains(got.html, "https://freehire.me/jobs?seniority=senior&amp;utm_source=email&amp;utm_medium=email") {
		t.Errorf("HTML tail does not link to the saved search: %s", got.html)
	}
	if strings.Contains(got.html, "/my/notifications/42/jobs") {
		t.Errorf("an overflowed digest must not link to its snapshot page: %s", got.html)
	}
}

// msgOf wraps one digest as the single-digest message every case here sends.
func msgOf(d notify.Digest) notify.Message {
	return notify.Message{UserID: digestUserID, Digests: []notify.Digest{d}}
}

func TestRender_BundleSubjectCountsAlertsAndSectionsNameThem(t *testing.T) {
	n := NewNotifier(&fakeSender{}, "notifications@freehire.me", "https://freehire.me/", testLinks())
	a := digest()
	b := notify.Digest{SavedSearchName: "My profile", Total: 1, Jobs: []notify.DigestJob{{Title: "Frontend", Slug: "frontend"}}}
	got := mustRender(t, n, notify.Message{UserID: digestUserID, Digests: []notify.Digest{a, b}}, testUnsubscribeURL(t))

	wantSubject := notify.JobCount(a.Total+1) + " from 2 job alerts"
	if got.subject != wantSubject {
		t.Errorf("subject = %q, want %q", got.subject, wantSubject)
	}
	// The search name is escaped in the HTML, so the first section is checked in the
	// text part and the plain-named one in both.
	if want := "for “" + a.SavedSearchName + "”"; !strings.Contains(got.text, want) {
		t.Errorf("text missing section %q", want)
	}
	if want := "1 new job for “My profile”"; !strings.Contains(got.html, want) || !strings.Contains(got.text, want) {
		t.Errorf("html and text must both carry section %q", want)
	}
}

// A paused SES account must soft-skip the digest, not count an attempt toward
// dead-lettering it.
func TestNotifier_SendSoftSkipsWhenSendingIsPaused(t *testing.T) {
	fs := &fakeSender{err: ErrSendingPaused}
	n := NewNotifier(fs, "notifications@freehire.me", "https://freehire.me", testLinks())

	err := n.Send(context.Background(), notify.ChannelEmail, "user@acme.com", msgOf(digest()))
	if !errors.Is(err, notify.ErrChannelNotConfigured) {
		t.Errorf("Send = %v, want notify.ErrChannelNotConfigured", err)
	}
}

func TestNotifier_RenderSponsoredJob(t *testing.T) {
	n := NewNotifier(&fakeSender{}, "notifications@freehire.me", "https://freehire.me/", testLinks())
	d := digest()
	d.Sponsored = &notify.SponsoredSlot{
		Job:  notify.DigestJob{Title: "Paid <role>", Company: "Ad Co", Slug: "paid"},
		Path: "/api/v1/sponsored/go/TOKEN",
	}
	got := mustRender(t, n, msgOf(d), testUnsubscribeURL(t))

	link := "https://freehire.me/api/v1/sponsored/go/TOKEN"
	for _, want := range []string{"Sponsored", link, "Paid &lt;role&gt;"} {
		if !strings.Contains(got.html, want) {
			t.Errorf("html missing %q", want)
		}
	}
	// The label is text, and the ad sits above the organic list.
	if strings.Index(got.html, "Sponsored") > strings.Index(got.html, "Go Dev") {
		t.Error("the sponsored job is not above the organic list")
	}
	if !strings.Contains(got.text, "Sponsored: Paid <role> — Ad Co\n  "+link) {
		t.Errorf("text = %q", got.text)
	}
	// The organic jobs keep their own links, and the ad never reuses the job page URL.
	if strings.Contains(got.html, "/jobs/paid") {
		t.Error("the ad links the job page directly, skipping the click redirect")
	}

	plain := mustRender(t, n, msgOf(digest()), testUnsubscribeURL(t))
	if strings.Contains(plain.html, "Sponsored") || strings.Contains(plain.text, "Sponsored") {
		t.Error("a digest without an ad renders the label")
	}
}

// A job with no employer destination (direct-apply or private) keeps the
// freehire page.
func TestNotifier_PageOnlyJobKeepsItsPage(t *testing.T) {
	n := NewNotifier(&fakeSender{}, "notifications@freehire.me", "https://freehire.me", testLinks())
	if got, want := n.jobURL(notify.DigestJob{Slug: "native-acme", StaysOnSite: true}), "https://freehire.me/jobs/native-acme?utm_source=email&utm_medium=email"; got != want {
		t.Errorf("jobURL = %q, want %q", got, want)
	}
}

// A template that fails to execute must stop the mail: the notify runner then
// counts a failed attempt and retries, instead of a digest landing with an empty
// body while every send reported success.
func TestNotifier_TemplateErrorSendsNothing(t *testing.T) {
	fs := &fakeSender{}
	n := NewNotifier(fs, "notifications@freehire.me", "https://freehire.me", testLinks())

	// Swap the body for one whose partial is missing: Parse accepts an unresolved
	// {{template}} and only Execute reports it, which is the error being dropped.
	previous := htmlTemplate
	t.Cleanup(func() { htmlTemplate = previous })
	htmlTemplate = template.Must(template.New("digest").Parse(`{{template "no-such-partial" .}}`))

	err := n.Send(context.Background(), notify.ChannelEmail, "user@acme.com", msgOf(digest()))
	if err == nil || !strings.Contains(err.Error(), "no-such-partial") {
		t.Fatalf("Send = %v, want the template error", err)
	}
	if fs.calls != 0 {
		t.Errorf("sender calls = %d, want 0: a mail whose body failed to render must not be sent", fs.calls)
	}
}
