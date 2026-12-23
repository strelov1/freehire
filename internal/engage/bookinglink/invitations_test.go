package bookinglink

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/strelov1/freehire/internal/application/calsync"
	"github.com/strelov1/freehire/internal/engage/emailnotify"
	"github.com/strelov1/freehire/internal/engage/emailprefs"
)

type invitationTestStore struct {
	queued   []Invitation
	recorded map[int64]string
	// stale books whose record no longer matches: cancelled meanwhile, or already
	// recorded by a worker whose lease outlived this one's.
	stale map[int64]bool
}

func (s *invitationTestStore) Claim(context.Context) (Invitation, bool, error) {
	if len(s.queued) == 0 {
		return Invitation{}, false, nil
	}
	in := s.queued[0]
	s.queued = s.queued[1:]
	return in, true, nil
}

func (s *invitationTestStore) Record(_ context.Context, in Invitation, meetURL string) error {
	if s.stale[in.BookingID] {
		return ErrNoLongerPending
	}
	s.recorded[in.BookingID] = meetURL
	return nil
}

type invitationSenderFunc func(context.Context, Invitation) (string, error)

func (f invitationSenderFunc) Invite(ctx context.Context, in Invitation) (string, error) {
	return f(ctx, in)
}

func TestPendingCalendarInvitationDoesNotPreventOtherInvitations(t *testing.T) {
	store := &invitationTestStore{
		queued:   []Invitation{{BookingID: 1}, {BookingID: 2}, {BookingID: 3}},
		recorded: map[int64]string{},
	}
	const meet = "https://meet.google.com/abc-defg-hij"
	sender := invitationSenderFunc(func(_ context.Context, in Invitation) (string, error) {
		switch in.BookingID {
		case 1:
			return "", calsync.ErrConferencePending
		case 2:
			return "", errors.New("calendar offline")
		default:
			return meet, nil
		}
	})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := RunInvitations(ctx, store, sender, 3); err == nil {
		t.Fatal("the calendar failure must reach the caller")
	}
	if len(store.recorded) != 1 || store.recorded[3] != meet {
		t.Fatalf("recorded invitations = %v, want only the successful one", store.recorded)
	}
}

// A record that no longer matches is skipped, never undone: a worker whose lease outlived
// another's comes back to a booking already recorded, and must not remove the confirmed
// meeting's event. A cancelled booking is the cancellation worker's, which waits for an
// invitation in flight. Either way the next invitation still goes out.
func TestARecordThatNoLongerMatchesIsSkippedAndTheEventStands(t *testing.T) {
	store := &invitationTestStore{
		queued:   []Invitation{{BookingID: 1}, {BookingID: 2}},
		recorded: map[int64]string{},
		stale:    map[int64]bool{1: true},
	}
	sender := invitationSenderFunc(func(_ context.Context, _ Invitation) (string, error) {
		return "https://meet.google.com/abc-defg-hij", nil
	})
	if err := RunInvitations(context.Background(), store, sender, 2); err != nil {
		t.Fatal(err)
	}
	if _, ok := store.recorded[1]; ok {
		t.Fatal("a stale claim must not record over the booking's state")
	}
	if store.recorded[2] != "https://meet.google.com/abc-defg-hij" {
		t.Fatalf("recorded = %v, want the second invitation to go out", store.recorded)
	}
}

type noticeTestStore struct {
	queued   []Notice
	recorded []int64
	fail     map[int64]bool
}

func (s *noticeTestStore) ClaimNotice(context.Context) (Notice, bool, error) {
	if len(s.queued) == 0 {
		return Notice{}, false, nil
	}
	n := s.queued[0]
	s.queued = s.queued[1:]
	return n, true, nil
}

func (s *noticeTestStore) RecordNotice(_ context.Context, n Notice) error {
	if s.fail[n.BookingID] {
		return errors.New("row vanished")
	}
	s.recorded = append(s.recorded, n.BookingID)
	return nil
}

type noticeSenderFunc func(context.Context, Notice) error

func (f noticeSenderFunc) Notify(ctx context.Context, n Notice) error { return f(ctx, n) }

// A failed send stays unrecorded so the lease brings it back; one failure does not stop
// the others; a record failure is reported but the send is not repeated.
func TestRunNoticesRecordsOnlySentNoticesAndKeepsGoing(t *testing.T) {
	store := &noticeTestStore{queued: []Notice{{BookingID: 1}, {BookingID: 2}, {BookingID: 3}}}
	sent := map[int64]bool{}
	sender := noticeSenderFunc(func(_ context.Context, n Notice) error {
		if n.BookingID == 1 {
			return errors.New("smtp down")
		}
		sent[n.BookingID] = true
		return nil
	})
	if err := RunNotices(context.Background(), store, sender, 10); err == nil {
		t.Fatal("the send failure must reach the caller")
	}
	if len(sent) != 2 || sent[1] {
		t.Fatalf("sent = %v, want bookings 2 and 3 only", sent)
	}
	if len(store.recorded) != 2 {
		t.Fatalf("recorded = %v, want the two sent", store.recorded)
	}
}

// A confirmation carries the link and the cancel link; a cancellation carries neither.
// Essential mail, no unsubscribe. A nil sender drops the mail and still counts as sent.
func TestMailerRendersAConfirmationAndACancellation(t *testing.T) {
	var sent []capturedMessage
	m := NewMailer(captureSender{&sent}, "noreply@freehire.test", "https://freehire.test/",
		func(int64) (string, bool, error) { return "tok", true, nil },
		func(int64) string { return "mt" })
	when := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	if err := m.Notify(context.Background(), Notice{BookingID: 5, LinkID: 9, StartsAt: when, EndsAt: when.Add(30 * time.Minute),
		RecruiterEmail: "jane@acme.com"}); err != nil {
		t.Fatal(err)
	}
	if err := m.Notify(context.Background(), Notice{Cancelled: true, BookingID: 5, StartsAt: when, EndsAt: when.Add(30 * time.Minute),
		RecruiterEmail: "jane@acme.com"}); err != nil {
		t.Fatal(err)
	}
	if len(sent) != 2 {
		t.Fatalf("sent %d messages, want 2", len(sent))
	}
	c, x := sent[0], sent[1]
	if c.Group != emailprefs.GroupEssential || c.UnsubscribeURL != "" || c.To != "jane@acme.com" {
		t.Fatalf("confirmation = %+v", c)
	}
	if !strings.Contains(c.Text, "https://freehire.test/booking/tok") ||
		!strings.Contains(c.Text, "https://freehire.test/booking/tok/cancel?b=5&m=mt") ||
		!strings.Contains(c.Text, "(UTC)") {
		t.Fatalf("confirmation text lacks the links or the zone:\n%s", c.Text)
	}
	if strings.Contains(x.Text, "http") || !strings.Contains(x.Text, "cancelled") {
		t.Fatalf("cancellation text must have no link:\n%s", x.Text)
	}
	// A recruiter who cancelled through the manage link is not mailed their own echo.
	if err := m.Notify(context.Background(), Notice{Cancelled: true, CancelledBy: CancelledByRecruiter, BookingID: 5,
		StartsAt: when, EndsAt: when.Add(30 * time.Minute), RecruiterEmail: "jane@acme.com"}); err != nil {
		t.Fatal(err)
	}
	if len(sent) != 2 {
		t.Fatalf("sent %d messages, want the recruiter's own cancellation to add none", len(sent))
	}
	if NewMailer(nil, "", "https://freehire.test", nil, nil).Notify(context.Background(), Notice{}) != nil {
		t.Fatal("a nil sender must drop the mail and report it sent")
	}
}

type capturedMessage struct {
	To, Text, UnsubscribeURL string
	Group                    emailprefs.Group
}

type captureSender struct{ to *[]capturedMessage }

func (s captureSender) Send(_ context.Context, m emailnotify.Message) error {
	*s.to = append(*s.to, capturedMessage{To: m.To, Text: m.Text, UnsubscribeURL: m.UnsubscribeURL, Group: m.Group})
	return nil
}

type cancellationTestStore struct {
	queued   []Cancellation
	recorded []int64
}

func (s *cancellationTestStore) ClaimCancellation(context.Context) (Cancellation, bool, error) {
	if len(s.queued) == 0 {
		return Cancellation{}, false, nil
	}
	c := s.queued[0]
	s.queued = s.queued[1:]
	return c, true, nil
}

func (s *cancellationTestStore) RecordCancellation(_ context.Context, c Cancellation) error {
	s.recorded = append(s.recorded, c.BookingID)
	return nil
}

type cancellationSenderFunc func(context.Context, Cancellation) error

func (f cancellationSenderFunc) Cancel(ctx context.Context, c Cancellation) error { return f(ctx, c) }

func TestRunCancellationsRetriesAFailedDeletion(t *testing.T) {
	store := &cancellationTestStore{queued: []Cancellation{{BookingID: 1}, {BookingID: 2}}}
	sender := cancellationSenderFunc(func(_ context.Context, c Cancellation) error {
		if c.BookingID == 1 {
			return errors.New("google 500")
		}
		return nil
	})
	if err := RunCancellations(context.Background(), store, sender, 10); err == nil {
		t.Fatal("the deletion failure must reach the caller")
	}
	if len(store.recorded) != 1 || store.recorded[0] != 2 {
		t.Fatalf("recorded = %v, want only booking 2", store.recorded)
	}
}
