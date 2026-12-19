package nudge

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/strelov1/freehire/internal/platform/db"
)

func TestDeliver_FollowUp_DeliversWhenStillSilent(t *testing.T) {
	chat := int64(555)
	store := &fakeStore{due: []int64{1}, row: deliveryRow(KindFollowUp, "applied", 25, true, true, []string{"telegram"}, &chat, "")}
	notifier := &fakeNotifier{}
	r := newRunner(store, notifier)

	stats, err := r.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(notifier.sent) != 1 || notifier.sent[0] != "telegram:555" {
		t.Errorf("sent = %v, want [telegram:555]", notifier.sent)
	}
	if len(store.delivered) != 1 {
		t.Errorf("delivered = %v, want [1]", store.delivered)
	}
	if stats.Delivered != 1 {
		t.Errorf("stats.Delivered = %d, want 1", stats.Delivered)
	}
}

func TestDeliver_FollowUp_CancelsWhenNoLongerSilent(t *testing.T) {
	// 5 days silent is back within "applied"'s tolerance by delivery time — a
	// reply must have arrived between MATCH and DELIVER.
	chat := int64(555)
	store := &fakeStore{due: []int64{1}, row: deliveryRow(KindFollowUp, "applied", 5, true, true, []string{"telegram"}, &chat, "")}
	notifier := &fakeNotifier{}
	r := newRunner(store, notifier)

	stats, err := r.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(notifier.sent) != 0 {
		t.Errorf("must not send a stale follow-up, sent %v", notifier.sent)
	}
	if len(store.cancelled) != 1 {
		t.Errorf("must cancel at fire, cancelled = %v", store.cancelled)
	}
	if stats.Cancelled != 1 {
		t.Errorf("stats.Cancelled = %d, want 1", stats.Cancelled)
	}
}

// The pre-send re-check must honour the same unconfirmed-reply guard as MATCH:
// a follow-up matched while silent is cancelled once a reply sits unconfirmed.
func TestDeliver_FollowUp_CancelsWhenReplyUnconfirmed(t *testing.T) {
	chat := int64(555)
	row := deliveryRow(KindFollowUp, "applied", 25, true, true, []string{"telegram"}, &chat, "")
	row.HasPendingSuggestion = true
	store := &fakeStore{due: []int64{1}, row: row}
	notifier := &fakeNotifier{}
	r := newRunner(store, notifier)

	stats, err := r.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(notifier.sent) != 0 {
		t.Errorf("must not send while a reply is unconfirmed, sent %v", notifier.sent)
	}
	if len(store.cancelled) != 1 {
		t.Errorf("must cancel at fire, cancelled = %v", store.cancelled)
	}
	if stats.Cancelled != 1 {
		t.Errorf("stats.Cancelled = %d, want 1", stats.Cancelled)
	}
}

// Interview prep is only worth sending while the listing is still open, even
// though the stage is still interview (settlement skips native-pending rows).
func TestDeliver_InterviewPrep_CancelsWhenJobClosed(t *testing.T) {
	chat := int64(555)
	store := &fakeStore{due: []int64{1}, row: deliveryRow(KindInterviewPrep, "interview", 0, true, false, []string{"telegram"}, &chat, "")}
	notifier := &fakeNotifier{}
	r := newRunner(store, notifier)

	if _, err := r.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(notifier.sent) != 0 {
		t.Errorf("must not send interview prep for a closed job, sent %v", notifier.sent)
	}
	if len(store.cancelled) != 1 {
		t.Errorf("must cancel at fire, cancelled = %v", store.cancelled)
	}
}

func TestDeliver_InterviewPrep_DeliversWhileStillInterview(t *testing.T) {
	chat := int64(555)
	store := &fakeStore{due: []int64{1}, row: deliveryRow(KindInterviewPrep, "interview", 0, true, true, []string{"telegram"}, &chat, "")}
	notifier := &fakeNotifier{}
	r := newRunner(store, notifier)

	if _, err := r.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(notifier.sent) != 1 {
		t.Errorf("sent = %v, want 1 message", notifier.sent)
	}
	if len(store.delivered) != 1 {
		t.Errorf("delivered = %v, want [1]", store.delivered)
	}
}

func TestDeliver_InterviewPrep_CancelsWhenStageMoved(t *testing.T) {
	chat := int64(555)
	store := &fakeStore{due: []int64{1}, row: deliveryRow(KindInterviewPrep, "offer", 0, true, true, []string{"telegram"}, &chat, "")}
	notifier := &fakeNotifier{}
	r := newRunner(store, notifier)

	if _, err := r.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(notifier.sent) != 0 {
		t.Errorf("must not send once the stage has moved on, sent %v", notifier.sent)
	}
	if len(store.cancelled) != 1 {
		t.Errorf("must cancel at fire, cancelled = %v", store.cancelled)
	}
}

func TestDeliver_JobClosed_DeliversWhileApplicationStillActive(t *testing.T) {
	chat := int64(555)
	// jobOpen=false: the job stays closed, which is the whole point of this kind.
	store := &fakeStore{due: []int64{1}, row: deliveryRow(KindJobClosed, "screening", 0, true, false, []string{"telegram"}, &chat, "")}
	notifier := &fakeNotifier{}
	r := newRunner(store, notifier)

	if _, err := r.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(notifier.sent) != 1 {
		t.Errorf("sent = %v, want 1 message", notifier.sent)
	}
	if len(store.delivered) != 1 {
		t.Errorf("delivered = %v, want [1]", store.delivered)
	}
}

func TestDeliver_JobClosed_CancelsWhenApplicationSettled(t *testing.T) {
	chat := int64(555)
	store := &fakeStore{due: []int64{1}, row: deliveryRow(KindJobClosed, "withdrawn", 0, true, false, []string{"telegram"}, &chat, "")}
	notifier := &fakeNotifier{}
	r := newRunner(store, notifier)

	if _, err := r.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(notifier.sent) != 0 {
		t.Errorf("must not send once the application has settled, sent %v", notifier.sent)
	}
	if len(store.cancelled) != 1 {
		t.Errorf("must cancel at fire, cancelled = %v", store.cancelled)
	}
}

func TestDeliver_CancelsWhenNotificationsDisabled(t *testing.T) {
	chat := int64(555)
	store := &fakeStore{due: []int64{1}, row: deliveryRow(KindFollowUp, "applied", 25, false, true, []string{"telegram"}, &chat, "")}
	notifier := &fakeNotifier{}
	r := newRunner(store, notifier)

	if _, err := r.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(notifier.sent) != 0 {
		t.Errorf("must not send once notifications are off, sent %v", notifier.sent)
	}
	if len(store.cancelled) != 1 {
		t.Errorf("must cancel at fire, cancelled = %v", store.cancelled)
	}
}

func TestDeliver_CancelsWhenJobClosed(t *testing.T) {
	chat := int64(555)
	store := &fakeStore{due: []int64{1}, row: deliveryRow(KindFollowUp, "applied", 25, true, false, []string{"telegram"}, &chat, "")}
	notifier := &fakeNotifier{}
	r := newRunner(store, notifier)

	if _, err := r.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(store.cancelled) != 1 {
		t.Errorf("closed job must be cancelled, cancelled = %v", store.cancelled)
	}
}

// untrackedRow simulates a nudge whose application row was deleted (by
// UntrackJob/UntrackApplicationByID) between MATCH and DELIVER: the LEFT JOIN
// leaves Stage invalid, same as a row that exists with a NULL stage, but
// ApplicationExists is false only for the former.
func untrackedRow(kind Kind) db.GetNudgeForDeliveryRow {
	chat := int64(555)
	row := deliveryRow(kind, "", 25, true, true, []string{"telegram"}, &chat, "")
	row.ApplicationExists = false
	return row
}

func TestActionable_FailsClosedWhenApplicationGone(t *testing.T) {
	for _, kind := range []Kind{KindFollowUp, KindInterviewPrep, KindJobClosed} {
		t.Run(string(kind), func(t *testing.T) {
			r := newRunner(&fakeStore{}, &fakeNotifier{})
			row := untrackedRow(kind)
			if kind == KindInterviewPrep {
				// Satisfy the pre-existing stage=="interview" check too, so this
				// case actually exercises the ApplicationExists gate rather than
				// passing on the stage check alone regardless of it.
				row.Stage = pgtype.Text{String: "interview", Valid: true}
			}
			if r.actionable(row) {
				t.Errorf("actionable() = true for an untracked application, want false (fail closed)")
			}
		})
	}
}

// The three auto-apply outcome kinds are the deliberate opposite of
// TestActionable_FailsClosedWhenApplicationGone above: their condition cannot lapse,
// so actionable() ignores stage/job-open/application-existence entirely. They answer an
// attempt the candidate started, so the nudge opt-in does not gate them either.
func TestActionable_AutoApplyOutcomeKinds_IgnoreEverything(t *testing.T) {
	for _, kind := range []Kind{KindAutoApplySubmitted, KindAutoApplyBlocked, KindAutoApplyFailed} {
		t.Run(string(kind), func(t *testing.T) {
			r := newRunner(&fakeStore{}, &fakeNotifier{})
			row := untrackedRow(kind) // no tracked application, job closed — still actionable
			if !r.actionable(row) {
				t.Errorf("actionable() = false for %s with notifications enabled, want true", kind)
			}
			row.NotificationsEnabled = false
			if !r.actionable(row) {
				t.Errorf("actionable() = false for %s with notifications disabled, want true", kind)
			}
		})
	}
}

// An account that never enabled a channel still hears about its auto-apply outcome, by
// email; every other kind keeps the account's own channels.
func TestChannelsFor_AutoApplyFallsBackToEmail(t *testing.T) {
	off := db.GetNudgeForDeliveryRow{Kind: string(KindAutoApplyBlocked)}
	if got := channelsFor(off); len(got) != 1 || got[0] != "email" {
		t.Errorf("channelsFor(blocked, no rule) = %v, want [email]", got)
	}
	tg := db.GetNudgeForDeliveryRow{Kind: string(KindAutoApplyBlocked), NotificationsEnabled: true, Channels: []string{"telegram"}}
	if got := channelsFor(tg); len(got) != 1 || got[0] != "telegram" {
		t.Errorf("channelsFor(blocked, telegram rule) = %v, want [telegram]", got)
	}
	if got := channelsFor(db.GetNudgeForDeliveryRow{Kind: string(KindFollowUp)}); len(got) != 0 {
		t.Errorf("channelsFor(follow-up, no rule) = %v, want none", got)
	}
}

func TestDeliver_CancelsWhenApplicationGone(t *testing.T) {
	// Stage.Valid=false with ApplicationExists=false must not be read as the
	// active `applied` stage, the way an invalid-but-still-tracked stage is.
	store := &fakeStore{due: []int64{1}, row: untrackedRow(KindFollowUp)}
	notifier := &fakeNotifier{}
	r := newRunner(store, notifier)

	if _, err := r.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(notifier.sent) != 0 {
		t.Errorf("must not send once the application is untracked, sent %v", notifier.sent)
	}
	if len(store.cancelled) != 1 {
		t.Errorf("must cancel at fire, cancelled = %v", store.cancelled)
	}
}

// A review-ready reminder is worth sending only while the job is open and the entry still waits.
func TestActionable_AutoApplyReviewReady_OnlyWhileJobOpen(t *testing.T) {
	r := newRunner(&fakeStore{}, &fakeNotifier{})
	row := untrackedRow(KindAutoApplyReviewReady)
	row.JobOpen, row.AutoApplyReviewPending = true, true
	if !r.actionable(row) {
		t.Error("actionable() = false for an open job still in review, want true")
	}
	row.JobOpen = false
	if r.actionable(row) {
		t.Error("actionable() = true for a closed job, want false")
	}
	// Decided (approved, declined, parked) while the nudge waited for delivery.
	row.JobOpen, row.AutoApplyReviewPending = true, false
	if r.actionable(row) {
		t.Error("actionable() = true for an entry no longer in review, want false")
	}
}

// A stopped attempt's job rows open the application chat; every other kind opens the job.
func TestJobLinks_StoppedAttemptOpensChat(t *testing.T) {
	mail, tg := emailCopy{origin: "https://x"}, newTelegramCopy("https://x")
	blocked := Message{Kind: KindAutoApplyBlocked, Slug: "s", JobTitle: "T"}
	if got, want := mail.jobURL(blocked), "https://x/my/tracking/s?utm_source=email&utm_medium=email&tab=auto_apply"; got != want {
		t.Errorf("email jobURL(blocked) = %q, want %q", got, want)
	}
	if got := tg.jobLine(blocked); !strings.Contains(got, `"https://x/my/tracking/s?tab=auto_apply"`) {
		t.Errorf("telegram jobLine(blocked) = %q, want the chat link", got)
	}
	if got, want := mail.jobURL(Message{Kind: KindJobClosed, Slug: "s"}), "https://x/jobs/s?utm_source=email&utm_medium=email"; got != want {
		t.Errorf("email jobURL(closed) = %q, want %q", got, want)
	}
}
