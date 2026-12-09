package nudge

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/strelov1/freehire/internal/engage/telegramnotify"
	"github.com/strelov1/freehire/internal/platform/db"
)

// Every prepared application the query returns is recorded once, keyed on its own
// created_at, and the query receives the configured age window and cooldown.
func TestMatch_ApplyPending_RecordsEachPreparedApplication(t *testing.T) {
	created := fixedNow.Add(-3 * 24 * time.Hour)
	store := &fakeStore{applyPending: []db.ListApplyPendingCandidatesRow{
		{UserID: 7, JobID: pgtype.Int8{Int64: 11, Valid: true}, CreatedAt: ts(created)},
		{UserID: 7, JobID: pgtype.Int8{Int64: 12, Valid: true}, CreatedAt: ts(created)},
		{UserID: 7, JobID: pgtype.Int8{}, CreatedAt: ts(created)}, // no job: skipped
	}}
	r := newRunner(store, &fakeNotifier{})

	if err := r.match(context.Background(), &Stats{}); err != nil {
		t.Fatal(err)
	}
	want := db.ListApplyPendingCandidatesParams{MinAgeDays: 2, WindowDays: 10, CooldownDays: 3}
	if store.applyPendingArg != want {
		t.Errorf("query args = %+v, want %+v", store.applyPendingArg, want)
	}
	var got []int64
	for _, rec := range store.recorded {
		if Kind(rec.Kind) != KindApplyPending {
			continue
		}
		if !rec.EpisodeKey.Time.Equal(created) {
			t.Errorf("episode key = %v, want the application's created_at %v", rec.EpisodeKey.Time, created)
		}
		got = append(got, rec.JobID)
	}
	if len(got) != 2 || got[0] != 11 || got[1] != 12 {
		t.Errorf("recorded jobs = %v, want [11 12]", got)
	}
}

// Worth sending only while the application is still prepared-but-unsent and the job open;
// like the auto-apply kinds, it does not need the nudge opt-in.
func TestActionable_ApplyPending(t *testing.T) {
	r := newRunner(&fakeStore{}, &fakeNotifier{})
	row := deliveryRow(KindApplyPending, "preparing", 0, false, true, nil, nil, "a@b.c")
	if !r.actionable(row) {
		t.Error("actionable() = false for a prepared application on an open job without the opt-in, want true")
	}
	enabled := row
	enabled.HasNotificationSettings, enabled.NotificationsEnabled = true, true
	if !r.actionable(enabled) {
		t.Error("actionable() = false with the activity group on, want true")
	}
	for name, mutate := range map[string]func(*db.GetNudgeForDeliveryRow){
		"applied since":    func(r *db.GetNudgeForDeliveryRow) { r.Stage = pgtype.Text{String: "applied", Valid: true} },
		"withdrawn":        func(r *db.GetNudgeForDeliveryRow) { r.Stage = pgtype.Text{String: "withdrawn", Valid: true} },
		"job closed":       func(r *db.GetNudgeForDeliveryRow) { r.JobOpen = false },
		"application gone": func(r *db.GetNudgeForDeliveryRow) { r.ApplicationExists = false },
		"applied_at kept on a card moved back": func(r *db.GetNudgeForDeliveryRow) {
			r.AppliedAt = pgtype.Timestamptz{Time: fixedNow, Valid: true}
		},
		"activity mail turned off": func(r *db.GetNudgeForDeliveryRow) { r.HasNotificationSettings = true },
	} {
		t.Run(name, func(t *testing.T) {
			lapsed := row
			mutate(&lapsed)
			if r.actionable(lapsed) {
				t.Errorf("actionable() = true when %s, want false", name)
			}
		})
	}
}

// An account with no notification rule still gets the reminder, by email.
func TestChannelsFor_ApplyPendingFallsBackToEmail(t *testing.T) {
	if got := channelsFor(db.GetNudgeForDeliveryRow{Kind: string(KindApplyPending)}); len(got) != 1 || got[0] != "email" {
		t.Errorf("channelsFor(apply-pending, no rule) = %v, want [email]", got)
	}
}

// Delivered, and kept out of the notification center, whose kinds are a closed API enum.
func TestDeliver_ApplyPending_SendsEmailWithoutNotificationRecord(t *testing.T) {
	row := deliveryRow(KindApplyPending, "preparing", 0, false, true, nil, nil, "a@b.c")
	store := &fakeStore{due: []int64{1}, row: row}
	notifier := &fakeNotifier{}
	r := newRunner(store, notifier)

	if _, err := r.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(notifier.sent) != 1 || notifier.sent[0] != "email:a@b.c" {
		t.Errorf("sent = %v, want one email", notifier.sent)
	}
	if len(store.delivered) != 1 {
		t.Errorf("delivered = %v, want the nudge marked delivered", store.delivered)
	}
	if len(store.recordedNotifications) != 0 {
		t.Errorf("recorded %d notification-center rows, want none", len(store.recordedNotifications))
	}
}

func TestEmailNotifier_ApplyPending_SingleAndBatch(t *testing.T) {
	sender := &captureSender{}
	n := NewEmailNotifier(sender, "jobs@freehire.me", "https://freehire.me", testLinks())
	ms := []Message{{UserID: testUserID, Kind: KindApplyPending, JobTitle: "Go Dev", Company: "Acme", Slug: "go-dev-acme"}}
	if err := n.Send(context.Background(), "email", "u@x.com", ms); err != nil {
		t.Fatalf("Send: %v", err)
	}
	if !strings.Contains(sender.subject, "haven't applied yet") || !strings.Contains(sender.subject, "Go Dev") {
		t.Errorf("subject = %q, want the not-applied wording and the job", sender.subject)
	}
	if !strings.Contains(sender.html, "https://freehire.me/jobs/go-dev-acme?utm_source=email") || !strings.Contains(sender.html, "Apply now") {
		t.Errorf("html = %q, want an Apply now button to the job page", sender.html)
	}

	sender = &captureSender{}
	n = NewEmailNotifier(sender, "jobs@freehire.me", "https://freehire.me", testLinks())
	if err := n.Send(context.Background(), "email", "u@x.com", batchOf(KindApplyPending, 3)); err != nil {
		t.Fatalf("Send: %v", err)
	}
	if !strings.Contains(sender.subject, "3 jobs") {
		t.Errorf("batch subject = %q, want the count", sender.subject)
	}
	if strings.Contains(sender.html+sender.text, "tailored") {
		t.Errorf("batch email claims tailored CVs, which manually prepared cards do not have")
	}
}

func TestTelegram_SingleNudgeWithAHugeTitleFitsTheLimit(t *testing.T) {
	long := strings.Repeat("<&>", 2000)
	body := newTelegramCopy("https://freehire.me").render([]Message{{Kind: KindApplyPending, JobTitle: long, Company: long, Slug: "x"}})
	if n := telegramnotify.UTF16Len(body); n > telegramnotify.MaxMessageLen {
		t.Errorf("single message is %d UTF-16 units, over Telegram's %d", n, telegramnotify.MaxMessageLen)
	}
	if !strings.Contains(body, "…") {
		t.Errorf("an over-long title should be visibly clipped")
	}
}

func TestTelegramAndPush_ApplyPending(t *testing.T) {
	tg := newTelegramCopy("https://freehire.me")
	single := tg.render([]Message{{Kind: KindApplyPending, JobTitle: "Go Dev", Company: "Acme", Slug: "go-dev-acme"}})
	if !strings.Contains(single, "/jobs/go-dev-acme") || !strings.Contains(single, `"https://freehire.me/my/tracking"`) {
		t.Errorf("telegram single = %q, want the job and the tracking board", single)
	}
	batch := tg.render(batchOf(KindApplyPending, 2))
	if !strings.Contains(batch, "<b>2</b>") || !strings.Contains(batch, "Already applied?") {
		t.Errorf("telegram batch = %q, want the count and the already-applied path", batch)
	}
	if strings.Contains(single+batch, "tailored") {
		t.Errorf("telegram copy claims a tailored CV, which a manually prepared card does not have")
	}
	if title, _ := renderNudgeBatch(KindApplyPending, batchOf(KindApplyPending, 2)); title != "✉️ Not applied yet" {
		t.Errorf("push title = %q", title)
	}
}
