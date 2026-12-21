package bookinglink

import (
	"context"
	"errors"
	"fmt"
	"html"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/strelov1/freehire/internal/engage/emailnotify"
	"github.com/strelov1/freehire/internal/engage/emailprefs"
	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/pgconv"
)

// notificationCancelled is the notification-center kind of a recruiter's cancellation.
// user_notifications.kind is free text, so it needs no migration.
const notificationCancelled = "booking_link_cancelled"

// NoticeQueries records what a cancellation told the candidate, in the request that
// cancelled. The recruiter's notices are mailed by the worker, which owns the transport.
type NoticeQueries struct {
	q *db.Queries
}

func NewNoticeQueries(q *db.Queries) *NoticeQueries { return &NoticeQueries{q: q} }

// RecruiterCancelled records a notification-center row for the candidate: the bell's answer
// to "the other side is told". The interviews page already lists the meeting as cancelled.
// A duplicate (the same booking cancelled twice cannot happen, but a retry can) records
// nothing more. A failure here never undoes the cancellation; it is logged and returned.
func (n *NoticeQueries) RecruiterCancelled(ctx context.Context, c Cancelled) error {
	owner, err := n.q.GetBookingLinkOwner(ctx, c.UserID)
	if err != nil {
		return err
	}
	_, err = n.q.RecordNotification(ctx, db.RecordNotificationParams{
		UserID: c.UserID, Kind: notificationCancelled,
		Title:    "Interview cancelled",
		Body:     fmt.Sprintf("%s cancelled the interview for %s.", c.RecruiterName, when(c.StartsAt, c.EndsAt, owner.Timezone.String)),
		DedupKey: pgconv.TextValid(fmt.Sprintf("%s:%d:%d", notificationCancelled, c.ID, c.UserID)),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	return err
}

// Notice is one notice to a recruiter: a confirmation, or the candidate's cancellation.
// Delivered by mail, the only surface a recruiter without an account has.
type Notice struct {
	// Cancelled says it is a cancellation rather than a confirmation; CancelledBy, who
	// did it, so a recruiter is not mailed their own.
	Cancelled      bool
	CancelledBy    CancelledBy
	BookingID      int64
	LinkID         int64
	StartsAt       time.Time
	EndsAt         time.Time
	RecruiterName  string
	RecruiterEmail string
}

// NoticeStore claims due notices to recruiters and records a sent one.
type NoticeStore interface {
	ClaimNotice(ctx context.Context) (Notice, bool, error)
	RecordNotice(ctx context.Context, notice Notice) error
}

// NoticeSender sends one notice to a recruiter.
type NoticeSender interface {
	Notify(ctx context.Context, notice Notice) error
}

// RunNotices delivers due notices to recruiters: confirmations of new bookings, and the
// candidate's cancellations. One at a time under a lease, as the calendar invitations are;
// a failed send stays due and retries after its lease.
func RunNotices(ctx context.Context, store NoticeStore, sender NoticeSender, limit int) error {
	var failures error
	for range limit {
		notice, ok, err := store.ClaimNotice(ctx)
		if err != nil || !ok {
			return errors.Join(failures, err)
		}
		if err := sender.Notify(ctx, notice); err != nil {
			failures = errors.Join(failures, fmt.Errorf("notice for booking %d: %w", notice.BookingID, err))
			continue
		}
		if err := store.RecordNotice(ctx, notice); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			failures = errors.Join(failures, fmt.Errorf("recording notice for booking %d: %w", notice.BookingID, err))
		}
	}
	return failures
}

// Cancellation is a cancelled booking whose calendar event still stands.
type Cancellation struct {
	BookingID int64
	EventID   string

	refreshTokenEnc string
}

// CancellationStore claims due event deletions and records a done one.
type CancellationStore interface {
	ClaimCancellation(ctx context.Context) (Cancellation, bool, error)
	RecordCancellation(ctx context.Context, cancellation Cancellation) error
}

// CancellationSender removes one event from the candidate's calendar.
type CancellationSender interface {
	Cancel(ctx context.Context, cancellation Cancellation) error
}

// RunCancellations removes the events of cancelled bookings. An event already gone is
// done, not failed; any other failure leaves the claim to retry.
func RunCancellations(ctx context.Context, store CancellationStore, sender CancellationSender, limit int) error {
	var failures error
	for range limit {
		cancellation, ok, err := store.ClaimCancellation(ctx)
		if err != nil || !ok {
			return errors.Join(failures, err)
		}
		if err := sender.Cancel(ctx, cancellation); err != nil {
			failures = errors.Join(failures, fmt.Errorf("calendar cancellation for booking %d: %w", cancellation.BookingID, err))
			continue
		}
		if err := store.RecordCancellation(ctx, cancellation); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			failures = errors.Join(failures, fmt.Errorf("recording calendar cancellation for booking %d: %w", cancellation.BookingID, err))
		}
	}
	return failures
}

// NoticeQueries also claims and records for the worker, over the same rows.
var (
	_ NoticeStore       = (*NoticeQueries)(nil)
	_ CancellationStore = (*NoticeQueries)(nil)
)

func (n *NoticeQueries) ClaimNotice(ctx context.Context) (Notice, bool, error) {
	row, err := n.q.ClaimBookingLinkNotice(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		return Notice{}, false, nil
	}
	if err != nil {
		return Notice{}, false, err
	}
	return Notice{
		BookingID: row.ID, LinkID: row.LinkID, StartsAt: row.StartsAt.Time, EndsAt: row.EndsAt.Time,
		RecruiterName: row.RecruiterName, RecruiterEmail: row.RecruiterEmail,
		Cancelled: row.NoticeKind.String == "cancelled", CancelledBy: CancelledBy(row.CancelledBy.String),
	}, true, nil
}

func (n *NoticeQueries) RecordNotice(ctx context.Context, in Notice) error {
	kind := "booked"
	if in.Cancelled {
		kind = "cancelled"
	}
	// No row is the notice having been replaced since the claim (a cancel turned the pending
	// 'booked' into 'cancelled'); the replacement is still due and goes on its own.
	_, err := n.q.RecordBookingLinkNotice(ctx, db.RecordBookingLinkNoticeParams{ID: in.BookingID, NoticeKind: kind})
	return err
}

func (n *NoticeQueries) ClaimCancellation(ctx context.Context) (Cancellation, bool, error) {
	row, err := n.q.ClaimBookingCalendarCancellation(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		return Cancellation{}, false, nil
	}
	if err != nil {
		return Cancellation{}, false, err
	}
	return Cancellation{BookingID: row.ID, EventID: eventID(uuid.UUID(row.CalendarEventKey.Bytes)), refreshTokenEnc: row.RefreshTokenEnc}, true, nil
}

func (n *NoticeQueries) RecordCancellation(ctx context.Context, in Cancellation) error {
	updated, err := n.q.RecordBookingCalendarCancelled(ctx, in.BookingID)
	if err == nil && updated != 1 {
		return errors.New("booking calendar cancellation no longer pending")
	}
	return err
}

// Mailer renders and sends the recruiter's notices: emailprefs.GroupEssential, because a
// commitment another person is holding an hour for is not an offer an unsubscribe could
// honour — the rule buddy mocks follow.
type Mailer struct {
	sender emailnotify.Sender
	from   string
	origin string
	// tokenFor derives the booking link's public token; ManageToken the cancel link's. Both
	// need the server key, which the service holds.
	tokenFor    func(linkID int64) (string, bool, error)
	manageToken func(bookingID int64) string
}

// NewMailer builds the recruiter's Mailer. A nil sender drops the mail and the worker still
// records the send, so a deployment with no transport does not retry forever.
func NewMailer(sender emailnotify.Sender, from, origin string, tokenFor func(int64) (string, bool, error), manageToken func(int64) string) *Mailer {
	return &Mailer{sender: sender, from: from, origin: strings.TrimRight(origin, "/"), tokenFor: tokenFor, manageToken: manageToken}
}

func (m *Mailer) Notify(ctx context.Context, in Notice) error {
	if m.sender == nil {
		return nil
	}
	if in.Cancelled {
		if in.CancelledBy == CancelledByRecruiter {
			return nil // their own cancellation, through the manage link: nothing to tell them
		}
		return m.send(ctx, in.RecruiterEmail, "Interview cancelled", fmt.Sprintf(
			"The candidate cancelled the interview for %s.", when(in.StartsAt, in.EndsAt, "")),
			"", "")
	}
	token, ok, err := m.tokenFor(in.LinkID)
	if err != nil || !ok {
		return fmt.Errorf("booking link %d: %w", in.LinkID, err)
	}
	cancelURL := fmt.Sprintf("%s/booking/%s/cancel?b=%d&m=%s", m.origin, token, in.BookingID, m.manageToken(in.BookingID))
	return m.send(ctx, in.RecruiterEmail, "Interview booked", fmt.Sprintf(
		"Your interview with the candidate is booked for %s.", when(in.StartsAt, in.EndsAt, "")),
		m.origin+"/booking/"+token, cancelURL)
}

func (m *Mailer) send(ctx context.Context, to, subject, line, bookingURL, cancelURL string) error {
	if m.sender == nil {
		return nil
	}
	var text, body strings.Builder
	text.WriteString(line + "\n\n")
	body.WriteString("<p>" + html.EscapeString(line) + "</p>")
	if bookingURL != "" {
		text.WriteString("Book another time: " + bookingURL + "\n")
		body.WriteString(`<p><a href="` + html.EscapeString(bookingURL) + `">Book another time</a></p>`)
	}
	if cancelURL != "" {
		text.WriteString("Cancel this meeting: " + cancelURL + "\n")
		body.WriteString(`<p><a href="` + html.EscapeString(cancelURL) + `">Cancel this meeting</a></p>`)
	}
	if err := m.sender.Send(ctx, emailnotify.Message{
		From: m.from, To: to, Subject: subject, Text: text.String(), HTML: body.String(),
		Group: emailprefs.GroupEssential,
	}); err != nil {
		return err
	}
	return nil
}

// when states a meeting in the reader's zone, naming the zone. An empty or non-IANA zone
// falls back to UTC AND SAYS SO, never to the other side's zone: a time labelled with a
// zone that is not the reader's is undetectably wrong.
func when(start, end time.Time, zoneName string) string {
	zone, ok := ianaZone(zoneName)
	if !ok {
		zone, zoneName = time.UTC, "UTC"
	}
	return fmt.Sprintf("%s – %s (%s)",
		start.In(zone).Format("Monday 2 January 2006, 15:04"), end.In(zone).Format("15:04"), zoneName)
}
