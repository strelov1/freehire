// Command mentorship-remind sends the reminders a booked mentorship session is due.
// Schedule it every few minutes.
//
// For each offset in mentorship.ReminderOffsets it takes the confirmed sessions starting
// within that window and not yet reminded at it, CLAIMS each reminder, and sends only the
// ones it won. Claim before send: sending first sends twice whenever recording fails.
//
// A session that has already started is never reminded about, so a late run does nothing
// rather than catching up. That predicate lives in the query, not here.
//
// A per-session delivery failure is counted and stepped over. The run exits non-zero only
// when it could not read the work at all.
//
// Needs DATABASE_URL and the mail configuration. Without a mail transport it is a no-op that
// never opens the pool: it must not merely skip sending, because claiming a reminder it
// cannot deliver would mark it sent forever.
//
// A second pass handles buddy mock interviews (buddy.SendDueMockReminders) with the same
// offsets, windows and claim order. A failure in one pass does not skip the other, and the
// run exits non-zero if either could not read its work.
package main

import (
	"context"
	"log"

	"github.com/strelov1/freehire/internal/ai/plan"
	"github.com/strelov1/freehire/internal/engage/bookinglink"
	"github.com/strelov1/freehire/internal/engage/buddy"
	"github.com/strelov1/freehire/internal/engage/emailnotify"
	"github.com/strelov1/freehire/internal/engage/mentorship"
	"github.com/strelov1/freehire/internal/platform/config"
	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/worker"
)

// maxPerRunDefault bounds one run per offset: systemd will not start a second instance while
// the first is active, so an unbounded run silently skips firings. Nothing is lost to the
// bound; what it does not reach is still due next run, and the offsets are hours wide.
const maxPerRunDefault = 500

func main() { worker.Main(run, emailnotify.HoldKeys("mentorship-remind")...) }

func run() int {
	// Gate before Bootstrap: an unconfigured deployment must not touch the database, so it
	// cannot claim a reminder it could never deliver.
	cfg := config.Load()
	if cfg.NotifyEmailFrom == "" || cfg.AWSRegion == "" {
		log.Print("mentorship-remind: no mail transport configured, nothing to send")
		return worker.Skip("AWS_REGION+NOTIFY_EMAIL_FROM")
	}

	ctx, _, pool, cleanup, err := worker.Bootstrap(context.Background())
	if err != nil {
		log.Printf("database: %v", err)
		return 1
	}
	defer cleanup()

	sender, err := emailnotify.NewClient(ctx, cfg.AWSRegion)
	if err != nil {
		log.Printf("mentorship-remind: mail transport: %v", err)
		return 1
	}
	sender = sender.WithSendingBreaker()

	q := db.New(pool)
	svc := mentorship.New(
		mentorship.NewQueriesRepository(q, pool),
		mentorship.Config{
			Notifier: mentorship.NewMailNotifier(sender, cfg.NotifyEmailFrom,
				cfg.FrontendOrigin+"/my/sessions"),
		},
	)
	// The buddy pass needs no messaging core: reminders never start a conversation.
	buddyRepo := buddy.NewQueriesRepository(q, pool)
	mocks := buddy.NewMockService(buddy.New(buddyRepo, nil), buddyRepo,
		buddy.NewMockMailNotifier(q, sender, cfg.NotifyEmailFrom, cfg.FrontendOrigin))

	exit := 0
	stats, err := svc.SendDueReminders(ctx, worker.EnvInt32OrDefault("MENTORSHIP_REMIND_MAX_PER_RUN", maxPerRunDefault))
	if err != nil {
		log.Printf("mentorship-remind: %v", err)
		exit = 1
	} else {
		log.Printf("mentorship-remind: sent=%d failed=%d", stats.Sent, stats.Failed)
	}
	mockStats, err := mocks.SendDueMockReminders(ctx, worker.EnvInt32OrDefault("MENTORSHIP_REMIND_MAX_PER_RUN", maxPerRunDefault))
	if err != nil {
		log.Printf("mentorship-remind: buddy mocks: %v", err)
		exit = 1
	} else {
		log.Printf("mentorship-remind: buddy mocks sent=%d failed=%d", mockStats.Sent, mockStats.Failed)
	}
	// Booking-link notices to recruiters: the confirmation of a booking, and the candidate's
	// cancellation. They wait for this worker because it holds the mail transport; the
	// calendar side of a cancellation is the interview-schedule worker's, which holds Google.
	// The link's token is derived from the API's JWT_SECRET, and a notice re-derives it: with
	// a different or missing secret it would rehash the link under a key of its own, and the
	// URL the candidate shared would stop resolving. So this pass waits for the secret, and
	// the reminder passes above are not held by it.
	if len(cfg.JWTSecret) < 32 {
		log.Print("mentorship-remind: JWT_SECRET is too short for booking links, their notices wait")
		return exit
	}
	bookings := bookinglink.New(
		bookinglink.NewQueriesRepository(q, pool), plan.NewStore(q, pool, plan.ConfigFromEnv()), []byte(cfg.JWTSecret), nil)
	if err := bookinglink.RunNotices(ctx, bookinglink.NewNoticeQueries(q), bookinglink.NewMailer(
		sender, cfg.NotifyEmailFrom, cfg.FrontendOrigin,
		func(linkID int64) (string, bool, error) { return bookings.TokenForLink(ctx, linkID) },
		bookings.ManageToken,
	), maxPerRunDefault); err != nil {
		log.Printf("mentorship-remind: booking links: %v", err)
		exit = 1
	}
	return exit
}
