package bookinglink

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/strelov1/freehire/internal/application/appevent"
	"github.com/strelov1/freehire/internal/application/gmailsync"
	"github.com/strelov1/freehire/internal/engage/availability"
	"github.com/strelov1/freehire/internal/engage/slots"
	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/pgconv"
	"github.com/strelov1/freehire/internal/platform/pgerr"
)

// constraintNoOverlap is the EXCLUDE that refuses two confirmed bookings for one candidate
// at once; its violation is the lost race.
const constraintNoOverlap = "booking_link_bookings_no_overlap"

// InterviewSource is application_interviews.source for a meeting booked through a link.
const InterviewSource = "booking_link"

// bookAttempts bounds the deadlock retry: two inserts into the GiST exclusion index can
// each wait on the other and Postgres aborts one with 40P01; the retry meets the EXCLUDE.
const bookAttempts = 3

// QueriesRepository is the Postgres Repository.
type QueriesRepository struct {
	q    *db.Queries
	pool *pgxpool.Pool
}

var _ Repository = (*QueriesRepository)(nil)

// NewQueriesRepository builds a QueriesRepository.
func NewQueriesRepository(q *db.Queries, pool *pgxpool.Pool) *QueriesRepository {
	return &QueriesRepository{q: q, pool: pool}
}

func (r *QueriesRepository) Upsert(ctx context.Context, userID, applicationID int64, seed, hash []byte, zone string) (Link, bool, error) {
	row, err := r.q.UpsertBookingLink(ctx, db.UpsertBookingLinkParams{
		UserID: userID, ApplicationID: applicationID, TokenSeed: seed, TokenHash: hash, Zone: zone,
	})
	return found(Link(row), err)
}

func (r *QueriesRepository) ForApplication(ctx context.Context, userID, applicationID int64) (Link, bool, error) {
	row, err := r.q.GetBookingLinkForApplication(ctx, db.GetBookingLinkForApplicationParams{
		UserID: userID, ApplicationID: applicationID,
	})
	return found(Link(row), err)
}

func (r *QueriesRepository) ByHash(ctx context.Context, hash []byte) (Link, bool, error) {
	row, err := r.q.GetBookingLinkByHash(ctx, hash)
	return found(Link(row), err)
}

func (r *QueriesRepository) ByID(ctx context.Context, linkID int64) (Link, bool, error) {
	row, err := r.q.GetBookingLinkByID(ctx, linkID)
	return found(Link(row), err)
}

func found(l Link, err error) (Link, bool, error) {
	if errors.Is(err, pgx.ErrNoRows) {
		return Link{}, false, nil
	}
	if err != nil {
		return Link{}, false, err
	}
	return l, true, nil
}

func (r *QueriesRepository) SetHash(ctx context.Context, linkID int64, hash []byte) error {
	return r.q.SetBookingLinkTokenHash(ctx, db.SetBookingLinkTokenHashParams{ID: linkID, TokenHash: hash})
}

func (r *QueriesRepository) Schedule(ctx context.Context, userID int64) (availability.Schedule, error) {
	return availability.New(r.q).Load(ctx, userID)
}

func (r *QueriesRepository) Busy(ctx context.Context, userID int64, from, to time.Time) ([]slots.Interval, error) {
	all, err := availability.New(r.q).Busy(ctx, []int64{userID}, from, to)
	return availability.Intervals(all[userID]), err
}

func (r *QueriesRepository) Booking(ctx context.Context, linkID, bookingID int64) (Booking, bool, error) {
	row, err := r.q.GetBookingLinkBooking(ctx, db.GetBookingLinkBookingParams{LinkID: linkID, ID: bookingID})
	if errors.Is(err, pgx.ErrNoRows) {
		return Booking{}, false, nil
	}
	if err != nil {
		return Booking{}, false, err
	}
	return Booking{
		ID: row.ID, LinkID: linkID, UserID: row.UserID,
		StartsAt: row.StartsAt.Time, EndsAt: row.EndsAt.Time,
		RecruiterName: row.RecruiterName, RecruiterEmail: row.RecruiterEmail,
		Status: row.Status, Invited: row.CalendarInvitedAt.Valid,
	}, true, nil
}

func (r *QueriesRepository) BookingByInterview(ctx context.Context, userID, interviewID int64) (int64, bool, error) {
	id, err := r.q.GetBookingLinkBookingByInterview(ctx, db.GetBookingLinkBookingByInterviewParams{
		UserID: userID, InterviewID: interviewID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, false, nil
	}
	return id, err == nil, err
}

func (r *QueriesRepository) Owner(ctx context.Context, userID int64) (Owner, error) {
	row, err := r.q.GetBookingLinkOwner(ctx, userID)
	if err != nil {
		return Owner{}, err
	}
	return Owner{Email: row.Email, Zone: row.Timezone.String}, nil
}

// Cancel flips the booking and marks the application's interview in one transaction, so
// the two can never disagree. The UPDATE's guards (confirmed, future, the owner's) make a
// second cancellation, a begun meeting and a stranger's id all match no row.
func (r *QueriesRepository) Cancel(ctx context.Context, userID, bookingID int64, by CancelledBy) (Cancelled, bool, error) {
	var c Cancelled
	err := pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		q := r.q.WithTx(tx)
		row, err := q.CancelBookingLinkBooking(ctx, db.CancelBookingLinkBookingParams{
			ID: bookingID, UserID: userID, CancelledBy: string(by),
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return errNotFound
		}
		if err != nil {
			return err
		}
		c = Cancelled{
			ID: row.ID, LinkID: row.LinkID, UserID: row.UserID,
			StartsAt: row.StartsAt.Time, EndsAt: row.EndsAt.Time,
			RecruiterName: row.RecruiterName, RecruiterEmail: row.RecruiterEmail,
			Status: "cancelled", Invited: row.CalendarInvitedAt.Valid,
		}
		_, err = q.MarkBookingLinkInterviewCancelled(ctx, db.MarkBookingLinkInterviewCancelledParams{
			UserID: row.UserID, BookingID: row.ID,
		})
		return err
	})
	if errors.Is(err, errNotFound) {
		return Cancelled{}, false, nil
	}
	if err != nil {
		return Cancelled{}, false, err
	}
	return c, true, nil
}

// errNotFound is Cancel's internal no-row signal across the transaction boundary.
var errNotFound = errors.New("bookinglink: booking not cancellable")

func (r *QueriesRepository) Book(ctx context.Context, b NewBooking) error {
	var err error
	for range bookAttempts {
		if err = r.bookTx(ctx, b); !pgerr.IsDeadlock(err) {
			break
		}
	}
	// SQLSTATE 23P01, not 23505; matched by name so another constraint is never mistaken for it.
	if name, ok := pgerr.ExclusionViolationConstraint(err); ok && name == constraintNoOverlap {
		return ErrSlotUnavailable
	}
	return err
}

// bookTx writes the booking and, in the same transaction, the application's interview and
// its interview_scheduled ledger event, so the meeting cannot exist without showing on the
// application.
func (r *QueriesRepository) bookTx(ctx context.Context, b NewBooking) error {
	return pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		q := r.q.WithTx(tx)
		id, err := q.InsertBookingLinkBooking(ctx, db.InsertBookingLinkBookingParams{
			LinkID: b.Link.ID, UserID: b.Link.UserID,
			StartsAt: pgconv.Instant(b.StartsAt), EndsAt: pgconv.Instant(b.EndsAt),
			RecruiterName: b.RecruiterName, RecruiterEmail: b.RecruiterEmail,
			CalendarWriteScope: gmailsync.CalendarEventsScope,
		})
		if err != nil {
			return err
		}
		_, err = q.UpsertApplicationInterview(ctx, db.UpsertApplicationInterviewParams{
			UserID:        b.Link.UserID,
			ApplicationID: b.Link.ApplicationID,
			IcalUid:       "booking:" + strconv.FormatInt(id.ID, 10),
			StartsAt:      pgconv.Instant(b.StartsAt),
			EndsAt:        pgconv.Instant(b.EndsAt),
			Title:         b.RecruiterName + " <" + b.RecruiterEmail + ">",
			Status:        "confirmed",
			Source:        InterviewSource,
			// The platform recording what an anonymous booker did: not the employer's own
			// pipeline, so not trusted for day math.
			EventSource: appevent.SourceSystem,
		})
		return err
	})
}
