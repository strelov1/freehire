package nudge

import (
	"context"
	"errors"
	"html/template"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/strelov1/freehire/internal/engage/emailnotify"
	"github.com/strelov1/freehire/internal/engage/emailprefs"
	"github.com/strelov1/freehire/internal/engage/mailtpl"
	"github.com/strelov1/freehire/internal/engage/notify"
	"github.com/strelov1/freehire/internal/engage/telegramnotify"
	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/json"
)

// captureSender records the last email an EmailNotifier sent.
type captureSender struct {
	subject, html, text string
}

func (s *captureSender) Send(_ context.Context, m emailnotify.Message) error {
	subject, html, text := m.Subject, m.HTML, m.Text
	s.subject, s.html, s.text = subject, html, text
	return nil
}

// batchOf builds n distinct nudges of one kind, so a test can push a message past
// its bounds without hand-writing the list.
func batchOf(kind Kind, n int) []Message {
	ms := make([]Message, n)
	for i := range ms {
		id := strconv.Itoa(i)
		ms[i] = Message{UserID: testUserID, Kind: kind, JobTitle: "Job " + id, Company: "Company " + id, Slug: "job-" + id, DaysSilent: 20 + i}
	}
	return ms
}

func TestEmailNotifier_BatchListsEveryNudgeUnderTheListLimit(t *testing.T) {
	sender := &captureSender{}
	n := NewEmailNotifier(sender, "jobs@freehire.me", "https://freehire.me", testLinks())

	if err := n.Send(context.Background(), "email", "u@x.com", batchOf(KindFollowUp, 3)); err != nil {
		t.Fatalf("Send: %v", err)
	}
	if !strings.Contains(sender.subject, "3 applications") {
		t.Errorf("subject = %q, want the batch count", sender.subject)
	}
	for i := 0; i < 3; i++ {
		if !strings.Contains(sender.html, "jobs/job-"+strconv.Itoa(i)) {
			t.Errorf("html is missing job-%d: %q", i, sender.html)
		}
	}
	if !strings.Contains(sender.html, "/my/tracking") {
		t.Errorf("a follow-up batch must lead to the tracking board: %q", sender.html)
	}
}

// job-closed has nothing left to track, so its batch leads to the saved list.
func TestEmailNotifier_JobClosedBatchLeadsToSavedJobs(t *testing.T) {
	sender := &captureSender{}
	n := NewEmailNotifier(sender, "jobs@freehire.me", "https://freehire.me", testLinks())

	if err := n.Send(context.Background(), "email", "u@x.com", batchOf(KindJobClosed, 2)); err != nil {
		t.Fatalf("Send: %v", err)
	}
	if !strings.Contains(sender.html, "/my/activity") {
		t.Errorf("html = %q, want the saved-jobs destination", sender.html)
	}
}

// interview-prep is about the application too, so its batch leads to the tracking
// board — the third kind, and the one neither of the two above covers.
func TestEmailNotifier_InterviewPrepBatchLeadsToTheTrackingBoard(t *testing.T) {
	sender := &captureSender{}
	n := NewEmailNotifier(sender, "jobs@freehire.me", "https://freehire.me", testLinks())

	if err := n.Send(context.Background(), "email", "u@x.com", batchOf(KindInterviewPrep, 2)); err != nil {
		t.Fatalf("Send: %v", err)
	}
	if !strings.Contains(sender.subject, "2 interviews") {
		t.Errorf("subject = %q, want the batch count", sender.subject)
	}
	if !strings.Contains(sender.html, "/my/tracking") {
		t.Errorf("html = %q, want the tracking-board destination", sender.html)
	}
}

// follow-up and interview-prep single-message notifications still lead to the
// general tracking board — only the three auto-apply outcome kinds deep-link.
func TestEmailNotifier_FollowUpAndInterviewPrepSingle_LeadToTheGeneralBoard(t *testing.T) {
	for _, kind := range []Kind{KindFollowUp, KindInterviewPrep} {
		t.Run(string(kind), func(t *testing.T) {
			sender := &captureSender{}
			n := NewEmailNotifier(sender, "jobs@freehire.me", "https://freehire.me", testLinks())
			ms := []Message{{UserID: testUserID, Kind: kind, JobTitle: "Go Dev", Company: "Acme", Slug: "go-dev-acme"}}
			if err := n.Send(context.Background(), "email", "u@x.com", ms); err != nil {
				t.Fatalf("Send: %v", err)
			}
			if !strings.Contains(sender.html, "https://freehire.me/my/tracking?utm_source=email") {
				t.Errorf("html = %q, want the bare tracking-board destination", sender.html)
			}
			if strings.Contains(sender.html, "/my/tracking/go-dev-acme") {
				t.Errorf("html = %q, must not deep-link to the specific application", sender.html)
			}
		})
	}
}

// The three auto-apply outcome kinds are about an application, same as
// follow-up/interview-prep, so a batch leads to the tracking board — never
// /my/activity, unlike job-closed. A single-application notification, unlike
// follow-up/interview-prep, deep-links straight to that application's drawer.
func TestEmailNotifier_AutoApplyOutcomeKinds_SingleAndBatch(t *testing.T) {
	cases := []struct {
		kind        Kind
		wantSubject string
	}{
		{KindAutoApplySubmitted, "Submitted"},
		{KindAutoApplyBlocked, "Needs your attention"},
		{KindAutoApplyFailed, "Couldn't submit"},
		{KindAutoApplyReviewReady, "Ready to send"},
	}
	for _, c := range cases {
		t.Run(string(c.kind)+"/single", func(t *testing.T) {
			sender := &captureSender{}
			n := NewEmailNotifier(sender, "jobs@freehire.me", "https://freehire.me", testLinks())
			ms := []Message{{UserID: testUserID, Kind: c.kind, JobTitle: "Go Dev", Company: "Acme", Slug: "go-dev-acme"}}
			if err := n.Send(context.Background(), "email", "u@x.com", ms); err != nil {
				t.Fatalf("Send: %v", err)
			}
			if !strings.Contains(sender.subject, c.wantSubject) {
				t.Errorf("subject = %q, want it to contain %q", sender.subject, c.wantSubject)
			}
			if !strings.Contains(sender.html, "/my/tracking/go-dev-acme") {
				t.Errorf("html = %q, want a deep link to the specific application", sender.html)
			}
		})
		t.Run(string(c.kind)+"/batch", func(t *testing.T) {
			sender := &captureSender{}
			n := NewEmailNotifier(sender, "jobs@freehire.me", "https://freehire.me", testLinks())
			if err := n.Send(context.Background(), "email", "u@x.com", batchOf(c.kind, 2)); err != nil {
				t.Fatalf("Send: %v", err)
			}
			if !strings.Contains(sender.subject, "2") {
				t.Errorf("subject = %q, want the batch count", sender.subject)
			}
			if !strings.Contains(sender.html, "https://freehire.me/my/tracking?utm_source=email") {
				t.Errorf("html = %q, want the bare tracking-board destination for a batch", sender.html)
			}
		})
	}
}

func TestTelegramNotifier_AutoApplyOutcomeKinds_SingleAndBatch(t *testing.T) {
	for _, kind := range []Kind{KindAutoApplySubmitted, KindAutoApplyBlocked, KindAutoApplyFailed, KindAutoApplyReviewReady} {
		t.Run(string(kind)+"/single", func(t *testing.T) {
			n := newTelegramCopy("https://freehire.me")
			got := n.render([]Message{{Kind: kind, JobTitle: "Go Dev", Company: "Acme", Slug: "go-dev-acme"}})
			if !strings.Contains(got, "Go Dev") || !strings.Contains(got, "Acme") {
				t.Errorf("render = %q, want the job title and company", got)
			}
			if !strings.Contains(got, "/my/tracking/go-dev-acme") {
				t.Errorf("render = %q, want a deep link to the specific application", got)
			}
		})
		t.Run(string(kind)+"/batch", func(t *testing.T) {
			n := newTelegramCopy("https://freehire.me")
			got := n.render(batchOf(kind, 2))
			if !strings.Contains(got, "<b>2</b>") {
				t.Errorf("render = %q, want the batch count", got)
			}
			// A batch within the list limit names each job individually (jobLine),
			// never a per-application deep link — batchDestination's bare-board link
			// only appears in the overflow tail, exercised by the "+more" tests below.
		})
	}
}

// follow-up and interview-prep single-message notifications still lead to the
// general tracking board — only the three auto-apply outcome kinds deep-link.
func TestTelegramNotifier_FollowUpAndInterviewPrepSingle_LeadToTheGeneralBoard(t *testing.T) {
	for _, kind := range []Kind{KindFollowUp, KindInterviewPrep} {
		t.Run(string(kind), func(t *testing.T) {
			n := newTelegramCopy("https://freehire.me")
			got := n.render([]Message{{Kind: kind, JobTitle: "Go Dev", Company: "Acme", Slug: "go-dev-acme"}})
			if !strings.Contains(got, "https://freehire.me/my/tracking\"") {
				t.Errorf("render = %q, want the bare tracking-board destination", got)
			}
			if strings.Contains(got, "/my/tracking/go-dev-acme") {
				t.Errorf("render = %q, must not deep-link to the specific application", got)
			}
		})
	}
}

func TestTelegramNotifier_InterviewPrepBatchHeadlinesTheCount(t *testing.T) {
	n := newTelegramCopy("https://freehire.me")
	got := n.render(batchOf(KindInterviewPrep, 2))

	if !strings.Contains(got, "interviewing for <b>2</b> roles") {
		t.Errorf("render = %q, want the interview-prep headline with a count", got)
	}
	if !strings.Contains(got, "jobs/job-0") {
		t.Errorf("render = %q, want the jobs listed", got)
	}
}

// The mail's button and the bot's tail read one rule, so they cannot point different
// ways for the same kind.
func TestBatchDestination_IsOneRuleForBothChannels(t *testing.T) {
	for _, kind := range []Kind{
		KindFollowUp, KindInterviewPrep, KindJobClosed,
		KindAutoApplySubmitted, KindAutoApplyBlocked, KindAutoApplyFailed,
	} {
		path, _ := batchDestination(kind)
		tg := newTelegramCopy("https://freehire.me").batchURL(kind)
		mail, _ := newEmailCopy("https://freehire.me").batchCTA(kind)
		if tg != "https://freehire.me"+path || !strings.HasPrefix(mail, "https://freehire.me"+path) {
			t.Errorf("%s: telegram %q and email %q disagree with %q", kind, tg, mail, path)
		}
	}
}

// The two bounds are different numbers on purpose: the message itemizes
// notify.ListLimit and counts the rest.
func TestEmailNotifier_BatchOverTheListLimitCountsTheRest(t *testing.T) {
	sender := &captureSender{}
	n := NewEmailNotifier(sender, "jobs@freehire.me", "https://freehire.me", testLinks())

	if err := n.Send(context.Background(), "email", "u@x.com", batchOf(KindFollowUp, notify.ListLimit+4)); err != nil {
		t.Fatalf("Send: %v", err)
	}
	if !strings.Contains(sender.html, "4 more") {
		t.Errorf("html = %q, want a tail counting the 4 omitted jobs", sender.html)
	}
	if strings.Contains(sender.html, "jobs/job-"+strconv.Itoa(notify.ListLimit)) {
		t.Errorf("html itemized past the list limit: %q", sender.html)
	}
	if !strings.Contains(sender.text, "+ 4 more") {
		t.Errorf("text = %q, want the same tail as the HTML", sender.text)
	}
}

// A batch of one must be indistinguishable from what shipped before grouping.
func TestEmailNotifier_SingleNudgeKeepsItsOwnWording(t *testing.T) {
	sender := &captureSender{}
	n := NewEmailNotifier(sender, "jobs@freehire.me", "https://freehire.me", testLinks())

	ms := []Message{{UserID: testUserID, Kind: KindFollowUp, JobTitle: "Go Dev", Company: "Acme", Slug: "go-dev-acme", DaysSilent: 12}}
	if err := n.Send(context.Background(), "email", "u@x.com", ms); err != nil {
		t.Fatalf("Send: %v", err)
	}
	if sender.subject != "Time to follow up: Go Dev at Acme" {
		t.Errorf("subject = %q, want the single-nudge line", sender.subject)
	}
}

func TestTelegramNotifier_BatchListsJobsAndCountsTheRest(t *testing.T) {
	n := newTelegramCopy("https://freehire.me")
	got := n.render(batchOf(KindFollowUp, notify.ListLimit+2))

	if !strings.Contains(got, "+ 2 more") {
		t.Errorf("render = %q, want a tail counting the 2 omitted jobs", got)
	}
	if !strings.Contains(got, "jobs/job-0") {
		t.Errorf("render = %q, want the first job listed", got)
	}
}

// An oversized body is rejected deterministically and every retry re-fails, so the
// message must fit whatever the batch holds.
func TestTelegramNotifier_BatchStaysUnderTheMessageLimit(t *testing.T) {
	n := newTelegramCopy("https://freehire.me")
	ms := batchOf(KindFollowUp, notify.ListLimit)
	long := strings.Repeat("Extremely Long Job Title ", 40)
	for i := range ms {
		ms[i].JobTitle = long
		ms[i].Company = long
	}

	if got := telegramnotify.UTF16Len(n.render(ms)); got > telegramnotify.MaxMessageLen {
		t.Errorf("rendered %d UTF-16 units, want at most %d", got, telegramnotify.MaxMessageLen)
	}
}

// The constructor wires the shared batchnotify.Telegram to the nudge copy: one post
// per batch, carrying the kind's heading and links rooted at the origin.
func TestTelegramNotifier_SendsTheNudgeCopyToTheChat(t *testing.T) {
	var got struct{ Text string }
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer api.Close()

	n := NewTelegramNotifier(telegramnotify.NewClientWithBase("t", api.URL), "https://freehire.me")
	if err := n.Send(context.Background(), notify.ChannelTelegram, "42", batchOf(KindFollowUp, 2)); err != nil {
		t.Fatalf("Send: %v", err)
	}
	if !strings.Contains(got.Text, "<b>2</b> of your applications have gone quiet") || !strings.Contains(got.Text, `href="https://freehire.me/`) {
		t.Errorf("posted text lacks the follow-up heading or an on-platform link: %q", got.Text)
	}
}

func TestTelegramNotifier_BatchEscapesSourceData(t *testing.T) {
	n := newTelegramCopy("https://freehire.me")
	ms := batchOf(KindFollowUp, 2)
	ms[0].JobTitle = "<script>x</script>"

	if got := n.render(ms); strings.Contains(got, "<script>") {
		t.Errorf("title must be HTML-escaped in the body, got %q", got)
	}
}

// Telegram parses these messages as HTML, so a title or company carrying
// markup characters must reach it escaped in both the single and the batch
// rendering: a raw AT&T or <Lead> makes Telegram reject every retry.
func TestTelegramNotifier_EscapesTitleAndCompany(t *testing.T) {
	n := newTelegramCopy("https://freehire.me")
	for name, ms := range map[string][]Message{
		"single": {{Kind: KindFollowUp, JobTitle: "R&D <Lead>", Company: "AT&T", Slug: "s", DaysSilent: 3}},
		"batch": {
			{Kind: KindFollowUp, JobTitle: "R&D <Lead>", Company: "AT&T", Slug: "a"},
			{Kind: KindFollowUp, JobTitle: "R&D <Lead>", Company: "AT&T", Slug: "b"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			got := n.render(ms)
			if !strings.Contains(got, "R&amp;D &lt;Lead&gt;") || !strings.Contains(got, "AT&amp;T") {
				t.Errorf("render = %q, want the title and company HTML-escaped", got)
			}
			if strings.Contains(got, "AT&T") || strings.Contains(got, "<Lead>") {
				t.Errorf("render = %q, must not carry a raw AT&T or <Lead>", got)
			}
		})
	}
}

// A failed attempt, like a blocked one, is answered in the application chat:
// both channels link the job there, not to the job page.
func TestJobLinks_FailedAttemptOpensChat(t *testing.T) {
	mail, tg := emailCopy{origin: "https://x"}, newTelegramCopy("https://x")
	failed := Message{Kind: KindAutoApplyFailed, Slug: "s", JobTitle: "T"}
	if got, want := mail.jobURL(failed), "https://x/my/tracking/s?utm_source=email&utm_medium=email&tab=auto_apply"; got != want {
		t.Errorf("email jobURL(failed) = %q, want %q", got, want)
	}
	if got := tg.jobLine(failed); !strings.Contains(got, `"https://x/my/tracking/s?tab=auto_apply"`) {
		t.Errorf("telegram jobLine(failed) = %q, want the chat link", got)
	}
}

// The single stopped-attempt mail's button opens the chat tab where the
// question waits, in both the HTML and the text body.
func TestEmailNotifier_StoppedAttemptSingleOpensChatTab(t *testing.T) {
	for _, kind := range []Kind{KindAutoApplyBlocked, KindAutoApplyFailed} {
		t.Run(string(kind), func(t *testing.T) {
			sender := &captureSender{}
			n := NewEmailNotifier(sender, "jobs@freehire.me", "https://freehire.me", testLinks())
			ms := []Message{{UserID: testUserID, Kind: kind, JobTitle: "Go Dev", Company: "Acme", Slug: "go-dev-acme"}}
			if err := n.Send(context.Background(), "email", "u@x.com", ms); err != nil {
				t.Fatalf("Send: %v", err)
			}
			wantText := "/my/tracking/go-dev-acme?utm_source=email&utm_medium=email&tab=auto_apply"
			wantHTML := "/my/tracking/go-dev-acme?utm_source=email&amp;utm_medium=email&amp;tab=auto_apply"
			if !strings.Contains(sender.html, wantHTML) {
				t.Errorf("html = %q, want the chat-tab link %q", sender.html, wantHTML)
			}
			if !strings.Contains(sender.text, wantText) {
				t.Errorf("text = %q, want the chat-tab link %q", sender.text, wantText)
			}
		})
	}
}

func TestPushNotifier_BatchIsOneNotificationWithoutADeepLink(t *testing.T) {
	lister := &fakePushTokenLister{tokens: map[int64][]db.UserPushToken{42: {{Token: "tok-1"}}}}
	transport := &fakePushTransport{}
	n := NewPushNotifier(lister, transport)

	if err := n.Send(context.Background(), "push", "42", batchOf(KindFollowUp, 3)); err != nil {
		t.Fatalf("Send: %v", err)
	}
	if len(transport.sent) != 1 {
		t.Fatalf("sent = %d, want 1 for one device and one batch", len(transport.sent))
	}
	got := transport.sent[0]
	if !strings.Contains(got.body, "3 of your applications") {
		t.Errorf("body = %q, want the batch count", got.body)
	}
	if got.data["slug"] != "" {
		t.Errorf("data[slug] = %q, want no deep link for a multi-job batch", got.data["slug"])
	}
}

// testLinks signs the unsubscribe URLs these mails carry. The secret only has to
// clear emailprefs' length floor - nothing here verifies a token.
func testLinks() *emailprefs.Links {
	return emailprefs.NewLinks("mail-test-secret-padded-to-32-byte", "https://freehire.me")
}

// testUserID is whose mail these samples are. Any positive id will do: the token
// only has to be mintable.
const testUserID int64 = 7

type pausedSender struct{}

func (pausedSender) Send(context.Context, emailnotify.Message) error {
	return emailnotify.ErrSendingPaused
}

// A paused SES account must soft-skip, not count an attempt toward dead-lettering.
func TestEmailNotifier_PausedTransportSoftSkips(t *testing.T) {
	n := NewEmailNotifier(pausedSender{}, "jobs@freehire.me", "https://freehire.me", testLinks())

	err := n.Send(context.Background(), "email", "u@x.com", batchOf(KindFollowUp, 1))
	if !errors.Is(err, ErrChannelNotConfigured) {
		t.Errorf("Send = %v, want a soft-skip (ErrChannelNotConfigured)", err)
	}
}

// A body that failed to render must not be mailed: the single-nudge and the
// batch template each report the error instead of sending what was written.
func TestEmailNotifier_RenderErrorSendsNothing(t *testing.T) {
	for name, swap := range map[string]func(){
		"single": func() {
			previous := bodies
			t.Cleanup(func() { bodies = previous })
			bodies = template.Must(mailtpl.Partials().New("nudge").Parse(`{{define "followup"}}{{template "no-such-partial" .}}{{end}}`))
		},
		"batch": func() {
			previous := batchTemplate
			t.Cleanup(func() { batchTemplate = previous })
			batchTemplate = template.Must(mailtpl.Partials().New("nudge-batch").Parse(`{{template "no-such-partial" .}}`))
		},
	} {
		t.Run(name, func(t *testing.T) {
			swap()
			sender := &captureSender{}
			n := NewEmailNotifier(sender, "jobs@freehire.me", "https://freehire.me", testLinks())
			ms := batchOf(KindFollowUp, 1)
			if name == "batch" {
				ms = batchOf(KindFollowUp, 2)
			}

			err := n.Send(context.Background(), "email", "u@x.com", ms)
			if err == nil || !strings.Contains(err.Error(), "no-such-partial") {
				t.Fatalf("Send = %v, want the template error", err)
			}
			if sender.subject != "" || sender.html != "" {
				t.Errorf("a mail was rendered for sending after the template failed: subject %q", sender.subject)
			}
		})
	}
}

// Telegram nudges are sent with parse_mode=HTML; both single-nudge copy
// (renderOne) and batch lines (jobLine) must escape job titles and companies.
func TestTelegramCopy_EscapesHTMLInSingleAndBatch(t *testing.T) {
	n := newTelegramCopy("https://freehire.me")

	single := n.render([]Message{{
		Kind:       KindFollowUp,
		JobTitle:   "R&D <Lead>",
		Company:    "AT&T",
		Slug:       "rd-lead-att",
		DaysSilent: 14,
	}})
	if !strings.Contains(single, "R&amp;D &lt;Lead&gt;") || !strings.Contains(single, "AT&amp;T") {
		t.Errorf("single render = %q, want HTML-escaped title and company", single)
	}
	if strings.Contains(single, "AT&T") || strings.Contains(single, "<Lead>") {
		t.Errorf("single render = %q, contains unescaped HTML", single)
	}

	batch := n.render([]Message{
		{Kind: KindFollowUp, JobTitle: "R&D <Lead>", Company: "AT&T", Slug: "job-a", DaysSilent: 14},
		{Kind: KindFollowUp, JobTitle: "Staff Dev", Company: "Johnson & Johnson", Slug: "job-b", DaysSilent: 15},
	})
	if !strings.Contains(batch, "R&amp;D &lt;Lead&gt;") || !strings.Contains(batch, "AT&amp;T") || !strings.Contains(batch, "Johnson &amp; Johnson") {
		t.Errorf("batch render = %q, want HTML-escaped title and companies", batch)
	}
	if strings.Contains(batch, "AT&T") || strings.Contains(batch, "Johnson & Johnson") || strings.Contains(batch, "<Lead>") {
		t.Errorf("batch render = %q, contains unescaped HTML", batch)
	}
}

// Failed auto-apply attempts must link to the application chat (?tab=auto_apply)
// in both email jobURL and Telegram batch lines, just like blocked attempts.
func TestStoppedAttemptLinks_FailedOpensChat(t *testing.T) {
	e := emailCopy{origin: "https://freehire.me"}
	gotURL := e.jobURL(Message{Kind: KindAutoApplyFailed, Slug: "go-dev-acme"})
	if !strings.Contains(gotURL, "/my/tracking/go-dev-acme") || !strings.Contains(gotURL, "tab=auto_apply") {
		t.Errorf("emailCopy.jobURL(failed) = %q, want /my/tracking/<slug> with tab=auto_apply", gotURL)
	}

	tg := newTelegramCopy("https://freehire.me")
	gotTG := tg.render(batchOf(KindAutoApplyFailed, 2))
	if !strings.Contains(gotTG, "/my/tracking/job-0") || !strings.Contains(gotTG, "tab=auto_apply") {
		t.Errorf("telegram batch(failed) = %q, want /my/tracking/<slug> with tab=auto_apply", gotTG)
	}
}

// Single blocked and failed auto-apply emails must point their CTA to the
// application's auto_apply chat tab in both HTML and plain text.
func TestEmailNotifier_StoppedAttemptSingle_LinksToAutoApplyChatTab(t *testing.T) {
	for _, kind := range []Kind{KindAutoApplyBlocked, KindAutoApplyFailed} {
		t.Run(string(kind), func(t *testing.T) {
			sender := &captureSender{}
			n := NewEmailNotifier(sender, "jobs@freehire.me", "https://freehire.me", testLinks())
			ms := []Message{{UserID: testUserID, Kind: kind, JobTitle: "Go Dev", Company: "Acme", Slug: "go-dev-acme"}}
			if err := n.Send(context.Background(), "email", "u@x.com", ms); err != nil {
				t.Fatalf("Send: %v", err)
			}
			wantText := "/my/tracking/go-dev-acme?utm_source=email&utm_medium=email&tab=auto_apply"
			if !strings.Contains(sender.text, wantText) {
				t.Errorf("text = %q, want %q", sender.text, wantText)
			}
			if !strings.Contains(sender.html, "/my/tracking/go-dev-acme") || !strings.Contains(sender.html, "tab=auto_apply") {
				t.Errorf("html = %q, want /my/tracking/go-dev-acme with tab=auto_apply", sender.html)
			}
		})
	}
}
