// Command tg-ingest is the standalone Telegram crawl worker. It loads the
// active channels from telegram_channels, fetches each channel's latest posts from
// the public t.me web preview, prefilters obvious non-vacancies, and stores new
// posts in the telegram_posts queue for the extraction worker (cmd/tg-extract).
// Run it on a schedule (e.g. cron); it crawls every channel once and exits. It
// exits non-zero when the run finished with any failures, so cron can alert.
package main

import (
	"context"
	"log"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/strelov1/freehire/internal/platform/json"

	"github.com/strelov1/freehire/internal/ingest/linksource"
	"github.com/strelov1/freehire/internal/ingest/sources"
	"github.com/strelov1/freehire/internal/ingest/telegram"
	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/pgconv"
	"github.com/strelov1/freehire/internal/platform/worker"
)

func main() {
	worker.Main(run)
}

func run() int {
	ctx, cfg, pool, cleanup, err := worker.Bootstrap(context.Background())
	if err != nil {
		log.Printf("database: %v", err)
		return 1
	}
	defer cleanup()
	q := db.New(pool)

	chanCfg, err := telegram.LoadChannels(ctx, q)
	if err != nil {
		log.Printf("config: %v", err)
		return 1
	}

	runner := telegram.CrawlRunner{
		Fetcher: telegram.NewFetcher(),
		Store:   &postStore{q: q},
		Delay:   2 * time.Second, // polite pacing toward t.me
		Links:   linkMatcher{reg: linksource.All(sources.NewClient())},
		// Without TYPESAFE_API_KEY there is no judge and the markers alone decide.
		Judge: telegram.JudgeFromKey(cfg.TypesafeAPIKey),
	}

	stats, err := runner.Run(ctx, chanCfg.Channels)
	if err != nil {
		log.Printf("crawl: %v", err)
		return 1
	}
	log.Printf("tg-ingest done: stored=%d (rescued=%d) filtered=%d failed=%d",
		stats.Stored, stats.Rescued, stats.Filtered, stats.Failed)
	return worker.ExitCode(stats.Failed, 0)
}

// postStore adapts the generated queries to telegram.PostStore.
type postStore struct {
	q *db.Queries
}

func (s *postStore) Insert(ctx context.Context, channel string, p telegram.Post, done bool) (bool, error) {
	var extractedAt pgtype.Timestamptz
	if done {
		extractedAt = pgconv.Instant(time.Now())
	}
	links := []byte("[]")
	if len(p.Links) > 0 {
		b, err := json.Marshal(p.Links)
		if err != nil {
			return false, err
		}
		links = b
	}
	rows, err := s.q.InsertTelegramPost(ctx, db.InsertTelegramPostParams{
		Channel:     channel,
		MsgID:       p.MsgID,
		Text:        p.Text,
		Links:       links,
		PostedAt:    pgconv.Instant(p.PostedAt),
		ExtractedAt: extractedAt,
	})
	if err != nil {
		return false, err
	}
	return rows > 0, nil
}

func (s *postStore) Requeue(ctx context.Context, channel string, msgID int64) (int64, error) {
	return s.q.RequeueTelegramPost(ctx, db.RequeueTelegramPostParams{Channel: channel, MsgID: msgID})
}

var _ telegram.PostStore = (*postStore)(nil)

// linkMatcher adapts the linksource registry to telegram.LinkMatcher, so the crawl keeps
// link-out digest posts whose teaser text alone does not look like a vacancy.
type linkMatcher struct {
	reg []linksource.Source
}

func (m linkMatcher) Matches(links []telegram.Link) bool {
	urls := make([]string, len(links))
	for i, l := range links {
		urls[i] = l.URL
	}
	return linksource.MatchesAny(m.reg, urls)
}

var _ telegram.LinkMatcher = linkMatcher{}
