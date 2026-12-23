-- Cancellation (GH #4919) and the recruiter's notices. A cancellation is a fact worth
-- dating: the History tab lists what happened to an application.
--
-- notice_kind names the one notice a booking owes its recruiter: 'booked' set as the booking
-- is written, 'cancelled' set when the candidate cancels, NULL once sent. One column rather
-- than two because a booking owes at most one at a time, and the worker claims it like the
-- calendar invitation, under a lease (notice_next_at), retrying a failed send.
--
-- calendar_cancel_at is set by a cancellation only when an event was minted, so the worker
-- removes it. Both default NULL: an existing booking, already invited, is never noticed or
-- cancelled by the worker.
ALTER TABLE booking_link_bookings
    ADD COLUMN cancelled_at timestamptz,
    ADD COLUMN cancelled_by text
        CHECK (cancelled_by IN ('candidate', 'recruiter')),
    ADD COLUMN notice_kind text
        CHECK (notice_kind IN ('booked', 'cancelled')),
    ADD COLUMN notice_next_at timestamptz,
    ADD COLUMN calendar_cancel_at timestamptz;

-- One partial index serves both claims: a notice the recruiter is owed, and an event to remove.
-- squawk-ignore require-concurrent-index-creation -- both predicate columns are added by this same migration, so every existing row is NULL in both when this runs and the index builds empty; the block is the table scan alone, on a table a month old. CONCURRENTLY would buy nothing and brings the INVALID-index failure mode.
CREATE INDEX IF NOT EXISTS booking_link_bookings_worker_due_idx
    ON booking_link_bookings (id)
    WHERE notice_next_at IS NOT NULL OR calendar_cancel_at IS NOT NULL;
