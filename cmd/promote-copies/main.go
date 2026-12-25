// Command promote-copies gives the open copies of a posting that has just closed a new original.
//
// Search lists only the original of a group of duplicates. When it closes, its open copies are listed
// nowhere until a marker pass elects another original, and the full passes (cmd/reindex) take hours to
// days to come round to a company. This worker reads the closings since its last run from job_changes
// and moves only their groups, so it runs every few minutes; the full passes stay the authority on what
// is a duplicate of what.
//
// Needs DATABASE_URL. A run cut short resumes where it stopped (marker_pass_cursors, "promote-copies").
package main

import (
	"context"
	"log"
	"time"

	"github.com/strelov1/freehire/internal/job/jobdedup"
	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/worker"
)

func main() { worker.Main(run) }

func run() int {
	ctx, _, pool, cleanup, err := worker.Bootstrap(context.Background())
	if err != nil {
		log.Printf("database: %v", err)
		return 1
	}
	defer cleanup()

	st, err := jobdedup.PromoteCopies(ctx, db.New(pool), time.Now())
	worker.ReportWork(st.Moved+st.Busy, st.Moved)
	log.Printf("promote-copies: promoted=%d moved=%d busy=%d since=%s",
		st.Promoted, st.Moved, st.Busy, st.Since.UTC().Format(time.RFC3339))
	if err != nil {
		log.Printf("promote-copies: %v", err)
		return 1
	}
	return 0
}
