//go:build integration

package bookinglink_test

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	aiplan "github.com/strelov1/freehire/internal/ai/plan"
	"github.com/strelov1/freehire/internal/application/gmailsync"
	"github.com/strelov1/freehire/internal/engage/bookinglink"
	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/testdb"
)

type paid struct{}

func (paid) RequirePaid(context.Context, int64) (aiplan.Tier, error) { return "", nil }

// nextWeekday10 is 10:00 Berlin on a weekday 2-6 days out: past the notice, inside the
// horizon, and never a weekend.
func nextWeekday10(t *testing.T) time.Time {
	t.Helper()
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	d := time.Now().In(berlin).AddDate(0, 0, 2)
	for d.Weekday() == time.Saturday || d.Weekday() == time.Sunday {
		d = d.AddDate(0, 0, 1)
	}
	return time.Date(d.Year(), d.Month(), d.Day(), 10, 0, 0, 0, berlin).UTC()
}

// A double book loses to the EXCLUDE as ErrSlotUnavailable, even when both requests race
// past the re-derivation; the winner's interview and ledger event are on the application.
func TestBookingTwiceIsRefusedAndTheWinnerShowsOnTheApplication(t *testing.T) {
	pool := testdb.Pool(t)
	ctx := context.Background()

	var user, app int64
	if err := pool.QueryRow(ctx, `INSERT INTO users (email) VALUES ('bl@example.test') RETURNING id`).Scan(&user); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx,
		`INSERT INTO applications (user_id, company_slug, role_title, applied_at) VALUES ($1, 'acme', 'Engineer', now()) RETURNING id`,
		user).Scan(&app); err != nil {
		t.Fatal(err)
	}

	svc := bookinglink.New(bookinglink.NewQueriesRepository(db.New(pool), pool), paid{}, []byte("k"), nil)
	tok, err := svc.Enable(ctx, user, app, "Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Enable(ctx, user+1, app, "Europe/Berlin"); !errors.Is(err, bookinglink.ErrNotFound) {
		t.Fatalf("someone else's application: %v", err)
	}

	at := nextWeekday10(t)
	var wg sync.WaitGroup
	errs := make([]error, 12)
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = svc.Book(ctx, bookinglink.BookInput{Token: tok, StartsAt: at, Name: "R" + strconv.Itoa(i), Email: "r@acme.com"})
		}()
	}
	wg.Wait()
	won := 0
	for _, err := range errs {
		switch {
		case err == nil:
			won++
		case !errors.Is(err, bookinglink.ErrSlotUnavailable):
			t.Fatalf("a losing booking must be ErrSlotUnavailable, got %v", err)
		}
	}
	if won != 1 {
		t.Fatalf("%d bookings won the same slot, want 1", won)
	}

	var source, status string
	var startsAt time.Time
	if err := pool.QueryRow(ctx,
		`SELECT source, status, starts_at FROM application_interviews WHERE application_id = $1`, app,
	).Scan(&source, &status, &startsAt); err != nil {
		t.Fatalf("interview row: %v", err)
	}
	if source != bookinglink.InterviewSource || status != "confirmed" || !startsAt.Equal(at) {
		t.Fatalf("interview = %s/%s at %v", source, status, startsAt)
	}
	var events int
	if err := pool.QueryRow(ctx,
		`SELECT count(*) FROM application_events WHERE application_id = $1 AND kind = 'interview_scheduled'`, app,
	).Scan(&events); err != nil || events != 1 {
		t.Fatalf("ledger events = %d, %v; want 1", events, err)
	}

	// A confirmed meeting freehire already shows on another application (no end: held 30
	// minutes) is busy time too.
	calendar := at.Add(2 * time.Hour)
	if _, err := pool.Exec(ctx, `INSERT INTO application_interviews
		(user_id, application_id, ical_uid, starts_at, status, source)
		VALUES ($1, $2, 'cal-1', $3, 'confirmed', 'calendar_google')`, user, app, calendar); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Book(ctx, bookinglink.BookInput{Token: tok, StartsAt: calendar, Name: "R", Email: "r@acme.com"}); !errors.Is(err, bookinglink.ErrSlotUnavailable) {
		t.Fatalf("booking over a calendar interview: %v", err)
	}

	res, err := svc.Slots(ctx, tok, "UTC")
	if err != nil {
		t.Fatal(err)
	}
	offered := map[time.Time]bool{}
	for _, s := range res.Slots {
		offered[s.Start.UTC()] = true
	}
	if offered[at] || offered[calendar] {
		t.Fatal("a busy slot is still offered")
	}
	if !offered[calendar.Add(30*time.Minute)] {
		t.Fatal("the slot after a 30-minute open-ended interview should be free")
	}
}

// Either side cancels a future booking: the row flips, the application's interview is marked
// cancelled while the ledger's interview_scheduled stands, the slot is offered again, and a
// second cancellation or a stranger's id matches nothing. The candidate by their interview's
// id, the recruiter by the link and the manage token.
func TestCancelFreesTheSlotMarksTheInterviewAndRefusesASecond(t *testing.T) {
	pool := testdb.Pool(t)
	ctx := context.Background()

	var user, app int64
	if err := pool.QueryRow(ctx, `INSERT INTO users (email) VALUES ('bl-cancel@example.test') RETURNING id`).Scan(&user); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx,
		`INSERT INTO applications (user_id, company_slug, role_title, applied_at) VALUES ($1, 'acme', 'Engineer', now()) RETURNING id`,
		user).Scan(&app); err != nil {
		t.Fatal(err)
	}

	svc := bookinglink.New(bookinglink.NewQueriesRepository(db.New(pool), pool), paid{}, []byte("k"), nil)
	tok, err := svc.Enable(ctx, user, app, "Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	at := nextWeekday10(t)
	_, err = svc.Book(ctx, bookinglink.BookInput{Token: tok, StartsAt: at, Name: "Jane", Email: "jane@acme.com"})
	if err != nil {
		t.Fatal(err)
	}

	var interviewID int64
	if err := pool.QueryRow(ctx,
		`SELECT id FROM application_interviews WHERE application_id = $1 AND ical_uid LIKE 'booking:%'`, app,
	).Scan(&interviewID); err != nil {
		t.Fatal(err)
	}

	// The candidate cancels by the interview's id.
	c, err := svc.Cancel(ctx, bookinglink.CancelInput{UserID: user, InterviewID: interviewID})
	if err != nil {
		t.Fatal(err)
	}
	if c.Status != "cancelled" || !c.StartsAt.Equal(at) {
		t.Fatalf("cancelled = %+v", c)
	}

	var status string
	if err := pool.QueryRow(ctx, `SELECT status FROM application_interviews WHERE id = $1`, interviewID).Scan(&status); err != nil || status != "cancelled" {
		t.Fatalf("interview status = %q, %v; want cancelled", status, err)
	}
	var events int
	if err := pool.QueryRow(ctx,
		`SELECT count(*) FROM application_events WHERE application_id = $1 AND kind = 'interview_scheduled'`, app,
	).Scan(&events); err != nil || events != 1 {
		t.Fatalf("ledger events = %d, %v; the scheduling happened, want 1", events, err)
	}
	var notice string
	if err := pool.QueryRow(ctx, `SELECT notice_kind FROM booking_link_bookings WHERE id = $1`, c.ID).Scan(&notice); err != nil || notice != "cancelled" {
		t.Fatalf("notice_kind = %q, %v; the recruiter is owed a cancellation", notice, err)
	}

	// The kind is what an acknowledgement clears, so a 'booked' still in flight cannot take
	// the cancellation with it: the recruiter learns of the cancellation either way.
	if n, err := db.New(pool).RecordBookingLinkNotice(ctx, db.RecordBookingLinkNoticeParams{ID: c.ID, NoticeKind: "booked"}); err != nil || n != 0 {
		t.Fatalf("acknowledging the replaced 'booked' = %d, %v; want no row", n, err)
	}
	if n, err := db.New(pool).RecordBookingLinkNotice(ctx, db.RecordBookingLinkNoticeParams{ID: c.ID, NoticeKind: "cancelled"}); err != nil || n != 1 {
		t.Fatalf("acknowledging the 'cancelled' = %d, %v; want the row", n, err)
	}

	// An event is removed by the booking's key, whether or not the invitation was recorded.
	// This candidate has no calendar grant, so the booking minted no event and there is
	// nothing to remove.
	var cancelAt pgtype.Timestamptz
	if err := pool.QueryRow(ctx, `SELECT calendar_cancel_at FROM booking_link_bookings WHERE id = $1`, c.ID).Scan(&cancelAt); err != nil {
		t.Fatal(err)
	}
	if cancelAt.Valid {
		t.Fatal("a booking with no event key must not queue a removal")
	}

	// The slot is offered again, and another recruiter can take it.
	res, err := svc.Slots(ctx, tok, "UTC")
	if err != nil {
		t.Fatal(err)
	}
	offered := false
	for _, iv := range res.Slots {
		if iv.Start.Equal(at) {
			offered = true
		}
	}
	if !offered {
		t.Fatalf("the cancelled slot %v is not offered again", at)
	}
	if _, err := svc.Book(ctx, bookinglink.BookInput{Token: tok, StartsAt: at, Name: "Bob", Email: "bob@acme.com"}); err != nil {
		t.Fatalf("re-booking the freed slot: %v", err)
	}

	// A second cancellation matches no row.
	if _, err := svc.Cancel(ctx, bookinglink.CancelInput{UserID: user, InterviewID: interviewID}); !errors.Is(err, bookinglink.ErrNotFound) {
		t.Fatalf("a second cancel must be ErrNotFound, got %v", err)
	}
	if _, err := svc.Cancel(ctx, bookinglink.CancelInput{UserID: user + 1, InterviewID: interviewID}); !errors.Is(err, bookinglink.ErrNotFound) {
		t.Fatalf("a stranger must get ErrNotFound, got %v", err)
	}

	// The recruiter cancels the new booking with the link and the manage token; a wrong one
	// is forbidden, not not-found.
	var bookingID int64
	if err := pool.QueryRow(ctx, `SELECT id FROM booking_link_bookings WHERE status = 'confirmed' AND user_id = $1`, user).Scan(&bookingID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Cancel(ctx, bookinglink.CancelInput{Token: tok, BookingID: bookingID, ManageToken: "wrong"}); !errors.Is(err, bookinglink.ErrForbidden) {
		t.Fatalf("a wrong manage token must be ErrForbidden, got %v", err)
	}
	if _, err := svc.Cancel(ctx, bookinglink.CancelInput{Token: tok, BookingID: bookingID, ManageToken: svc.ManageToken(bookingID)}); err != nil {
		t.Fatalf("the recruiter's cancel: %v", err)
	}
	var confirmed int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM booking_link_bookings WHERE user_id = $1 AND status = 'confirmed'`, user).Scan(&confirmed); err != nil || confirmed != 0 {
		t.Fatalf("confirmed bookings = %d, %v; want 0", confirmed, err)
	}
}

// With a calendar grant the booking names an event as it is written, and a cancel queues
// that event's removal before any invitation records it: Google may already have minted
// the event (a Meet still provisioning, or a race with the record), and it must not outlive
// the meeting. The claim names the same event the invitation would.
func TestCancelQueuesTheEventsRemovalBeforeTheInvitationIsRecorded(t *testing.T) {
	pool := testdb.Pool(t)
	ctx := context.Background()

	var user, app int64
	if err := pool.QueryRow(ctx, `INSERT INTO users (email, interview_calendar_invites_enabled)
		VALUES ('bl-cancel-event@example.test', true) RETURNING id`).Scan(&user); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO gmail_connections (user_id, email, refresh_token_enc, scopes)
		VALUES ($1, 'bl-cancel-event@example.test', 'enc', ARRAY[$2])`, user, gmailsync.CalendarEventsScope); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx,
		`INSERT INTO applications (user_id, company_slug, role_title, applied_at) VALUES ($1, 'acme', 'Engineer', now()) RETURNING id`,
		user).Scan(&app); err != nil {
		t.Fatal(err)
	}

	svc := bookinglink.New(bookinglink.NewQueriesRepository(db.New(pool), pool), paid{}, []byte("k"), nil)
	tok, err := svc.Enable(ctx, user, app, "Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	at := nextWeekday10(t)
	if _, err := svc.Book(ctx, bookinglink.BookInput{Token: tok, StartsAt: at, Name: "Jane", Email: "jane@acme.com"}); err != nil {
		t.Fatal(err)
	}

	var bookingID int64
	var invitedAt, cancelAt pgtype.Timestamptz
	if err := pool.QueryRow(ctx, `SELECT id, calendar_invited_at FROM booking_link_bookings WHERE user_id = $1`, user).
		Scan(&bookingID, &invitedAt); err != nil {
		t.Fatal(err)
	}
	if invitedAt.Valid {
		t.Fatal("no worker ran; the invitation must be unrecorded")
	}

	if _, err := svc.Cancel(ctx, bookinglink.CancelInput{UserID: user, InterviewID: interviewIDOf(t, pool, app, bookingID)}); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT calendar_cancel_at FROM booking_link_bookings WHERE id = $1`, bookingID).Scan(&cancelAt); err != nil || !cancelAt.Valid {
		t.Fatalf("calendar_cancel_at = %v, %v; want queued while the invitation is unrecorded", cancelAt, err)
	}
	claim, ok, err := bookinglink.NewNoticeQueries(db.New(pool)).ClaimCancellation(ctx)
	if err != nil || !ok {
		t.Fatalf("claiming the removal = %v, %v; want one", ok, err)
	}
	if claim.BookingID != bookingID || !strings.HasPrefix(claim.EventID, "freehire") || len(claim.EventID) != len("freehire")+32 {
		t.Fatalf("claim = %+v; want this booking's event, named by its key", claim)
	}
}

// interviewIDOf resolves the application interview a booking wrote, the way the candidate's
// lists do.
func interviewIDOf(t *testing.T, pool *pgxpool.Pool, app, bookingID int64) int64 {
	t.Helper()
	var id int64
	if err := pool.QueryRow(context.Background(),
		`SELECT id FROM application_interviews WHERE application_id = $1 AND ical_uid = 'booking:' || $2::bigint::text`, app, bookingID,
	).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// A cancellation waits for an invitation still in flight: the invitation's claim holds its
// lease over the Google call, during which the event may still be created, so the removal
// stays queued until the lease is out and then goes ahead, by the booking's event key.
func TestACancellationWaitsForAnInvitationInFlight(t *testing.T) {
	pool := testdb.Pool(t)
	ctx := context.Background()

	var user, app int64
	if err := pool.QueryRow(ctx, `INSERT INTO users (email, interview_calendar_invites_enabled)
		VALUES ('bl-cancel-waits@example.test', true) RETURNING id`).Scan(&user); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO gmail_connections (user_id, email, refresh_token_enc, scopes)
		VALUES ($1, 'bl-cancel-waits@example.test', 'enc', ARRAY[$2])`, user, gmailsync.CalendarEventsScope); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx,
		`INSERT INTO applications (user_id, company_slug, role_title, applied_at) VALUES ($1, 'acme', 'Engineer', now()) RETURNING id`,
		user).Scan(&app); err != nil {
		t.Fatal(err)
	}

	svc := bookinglink.New(bookinglink.NewQueriesRepository(db.New(pool), pool), paid{}, []byte("k"), nil)
	tok, err := svc.Enable(ctx, user, app, "Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	at := nextWeekday10(t)
	if _, err := svc.Book(ctx, bookinglink.BookInput{Token: tok, StartsAt: at, Name: "Jane", Email: "jane@acme.com"}); err != nil {
		t.Fatal(err)
	}
	var bookingID int64
	if err := pool.QueryRow(ctx, `SELECT id FROM booking_link_bookings WHERE user_id = $1`, user).Scan(&bookingID); err != nil {
		t.Fatal(err)
	}

	// The invitation worker claims the booking, and is now on the wire to Google.
	invitations := bookinglink.NewInvitationQueries(db.New(pool), 0, "")
	invitation, ok, err := invitations.Claim(ctx)
	if err != nil || !ok {
		t.Fatalf("claiming the invitation = %v, %v; want one", ok, err)
	}
	if _, err := svc.Cancel(ctx, bookinglink.CancelInput{UserID: user, InterviewID: interviewIDOf(t, pool, app, bookingID)}); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := bookinglink.NewNoticeQueries(db.New(pool)).ClaimCancellation(ctx); err != nil || ok {
		t.Fatalf("claiming the removal under an invitation in flight = %v, %v; want none until its lease is out", ok, err)
	}

	// The lease runs out: the event may have been created meanwhile, and is removed now.
	if _, err := pool.Exec(ctx, `UPDATE booking_link_bookings SET calendar_invitation_next_at = now() - interval '1 second' WHERE id = $1`, bookingID); err != nil {
		t.Fatal(err)
	}
	claim, ok, err := bookinglink.NewNoticeQueries(db.New(pool)).ClaimCancellation(ctx)
	if err != nil || !ok {
		t.Fatalf("claiming the removal after the lease = %v, %v; want one", ok, err)
	}
	if claim.BookingID != bookingID {
		t.Fatalf("claim = %+v; want this booking's", claim)
	}

	// The removal found nothing and is done; the stalled invitation then creates the event.
	// Its record matches no confirmed booking and queues the removal again.
	notices := bookinglink.NewNoticeQueries(db.New(pool))
	if err := notices.RecordCancellation(ctx, claim); err != nil {
		t.Fatal(err)
	}
	if err := invitations.Record(ctx, invitation, "https://meet.google.com/abc"); !errors.Is(err, bookinglink.ErrNoLongerPending) {
		t.Fatalf("recording a cancelled booking's invitation = %v; want ErrNoLongerPending", err)
	}
	if late, ok, err := notices.ClaimCancellation(ctx); err != nil || !ok || late.BookingID != bookingID {
		t.Fatalf("claiming the late event's removal = %+v, %v, %v; want this booking's", late, ok, err)
	}
}
