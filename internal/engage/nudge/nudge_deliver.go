package nudge

import (
	"context"
	"errors"
	"log"

	"github.com/strelov1/freehire/internal/engage/batchnotify"
	"github.com/strelov1/freehire/internal/engage/notify"
	"github.com/strelov1/freehire/internal/platform/db"
)

// deliverBatch sends one (account, kind) batch as a single message per channel and
// finalizes every ledger row in it: one send outcome decides all of its nudges.
func (r *Runner) deliverBatch(ctx context.Context, b *batch, stats *Stats) {
	sent, failedErr, undeliverable := r.deliverChannels(ctx, b.info, b.msgs)

	switch {
	case sent > 0:
		if failedErr != nil {
			log.Printf("nudge: user %d %s delivered with a co-channel error: %v", b.info.UserID, b.info.Kind, failedErr)
		}
		for _, id := range b.ids {
			if _, err := r.store.MarkNudgeDelivered(ctx, id); err != nil {
				log.Printf("nudge: mark delivered %d: %v", id, err)
			}
		}
		r.recordNotification(ctx, b)
		stats.Delivered += len(b.ids)
		stats.Messages += sent
	case failedErr != nil:
		log.Printf("nudge: deliver %s batch for user %d: %v", b.info.Kind, b.info.UserID, failedErr)
		for _, id := range b.ids {
			if err := r.store.RecordNudgeDeliveryFailure(ctx, db.RecordNudgeDeliveryFailureParams{
				ID:          id,
				LastError:   failedErr.Error(),
				MaxAttempts: r.cfg.MaxAttempts,
			}); err != nil {
				log.Printf("nudge: record failure %d: %v", id, err)
			}
		}
		stats.Failed += len(b.ids)
	case undeliverable:
		// No channel has a destination, and that cannot change while the
		// trigger holds: releasing would re-claim the same oldest rows every
		// pass and starve every newer nudge behind them. Cancel instead.
		for _, id := range b.ids {
			n, err := r.store.CancelNudgeAtFire(ctx, id)
			if err != nil {
				log.Printf("nudge: cancel undeliverable %d: %v", id, err)
				r.release(ctx, id)
				continue
			}
			if n > 0 {
				stats.Cancelled++
			}
		}
	default:
		for _, id := range b.ids {
			r.release(ctx, id)
		}
		stats.SoftSkips += len(b.ids)
	}
}

// deliverChannels attempts each configured channel that has a usable destination,
// sending the whole batch as one message per channel. It reports how many messages
// landed (a count, since email plus Telegram is two) and the last hard error; a
// channel with no destination or no notifier is a soft-skip. One successful channel
// makes the batch delivered. undeliverable reports that no channel had a
// destination and no notifier was merely unconfigured, so the batch can never
// land while its trigger holds.
func (r *Runner) deliverChannels(ctx context.Context, info db.GetNudgeForDeliveryRow, msgs []Message) (sent int, failedErr error, undeliverable bool) {
	sawDestination, sawUnconfigured := false, false
	for _, ch := range channelsFor(info) {
		dest, ok := notify.Recipient(ch, recipientInfo(info))
		if !ok {
			continue
		}
		sawDestination = true
		err := r.notifier.Send(ctx, ch, dest, msgs)
		if errors.Is(err, notify.ErrChannelNotConfigured) {
			sawUnconfigured = true
			continue
		}
		// Closed for good: forget it and skip this channel without recording a
		// failure; a nudge whose other channel worked is still delivered.
		if errors.Is(err, notify.ErrRecipientGone) {
			batchnotify.UnlinkTelegram(ctx, r.store, "nudge", info.UserID, err)
			continue
		}
		if err != nil {
			failedErr = err
			continue
		}
		sent++
	}
	return sent, failedErr, !sawDestination && !sawUnconfigured
}
