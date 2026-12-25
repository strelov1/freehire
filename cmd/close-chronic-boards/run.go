package main

import (
	"context"
	"log"
	"math"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/strelov1/freehire/internal/ingest/sources"
	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/externalid"
)

// maxBoardsClosedPerRun bounds the boards one pass closes jobs on. A safety rail, not a working
// limit: a run that needs more than this is worth a human noticing.
//
// It counts boards closed ON, never boards read. A drained board keeps qualifying, since nothing
// in board_health records the close, so a limit on the list re-reads the same oldest boards every
// run and never reaches the ones behind them (freehire#5880).
const maxBoardsClosedPerRun = 10000

// closeReport summarizes one pass of a safety net: boards read, boards skipped as
// region-ambiguous, boards maxBoardsClosedPerRun left unread, and jobs closed (or, without its
// --apply flag, that would close).
type closeReport struct {
	boardsProcessed        int
	boardsSkippedAmbiguous int
	boardsLeft             int
	jobsAffected           int64
	// silentSources holds the open jobs the empty-feed pass left alone, by source: see
	// splitSilentSources.
	silentSources map[string]int64
}

// boardRef is the (provider, board) identity the region-ambiguity check and log lines need,
// common to a chronic row and an empty-feed row. The two list queries return distinct generated
// types, so the helpers take this.
type boardRef struct{ provider, board, region string }

// String renders a health record the way both passes' logs name one: "provider/board", or just
// the provider for a boardless record, whose empty board would otherwise print a trailing slash.
func (b boardRef) String() string {
	if b.board == "" {
		return b.provider
	}
	if b.region != "" {
		return b.provider + "/" + b.board + " (" + b.region + ")"
	}
	return b.provider + "/" + b.board
}

// isRegionAmbiguous reports whether ref's board name is registered under more than one region
// for its provider (see CountBoardHealthRegions), the hazard ambiguousRegionBoards guards
// against in the ordinary sweep. A boardless provider's record (board == "") is never ambiguous.
func isRegionAmbiguous(ctx context.Context, q *db.Queries, ref boardRef) (bool, error) {
	if ref.board == "" {
		return false, nil
	}
	regions, err := q.CountBoardHealthRegions(ctx, db.CountBoardHealthRegionsParams{Provider: ref.provider, Board: ref.board})
	if err != nil {
		return false, err
	}
	return regions > 1, nil
}

// logAmbiguousSkip and logBoardAction are the two passes' shared log lines; kind names which
// safety net is speaking ("chronic", "empty-feed") so one worker's output stays readable when
// both passes have something to say in the same run.
func logAmbiguousSkip(kind string, ref boardRef) {
	log.Printf("close-chronic-boards: skipping %s board %s — its board name is region-ambiguous "+
		"(board_health holds it under more than one region, and jobs.external_id carries no region), "+
		"so a board-scoped close could close a healthy region's jobs alongside this one", kind, ref)
}

func logBoardAction(kind string, ref boardRef, n int64, apply bool, applyFlag string) {
	if apply {
		log.Printf("close-chronic-boards: closed %d job(s) for %s board %s", n, kind, ref)
		return
	}
	log.Printf("close-chronic-boards: would close %d job(s) for %s board %s (%s to close)", n, kind, ref, applyFlag)
}

// pass is what one safety net adds to the loop they share.
type pass struct {
	kind      string // names the net in the log
	apply     bool
	applyFlag string // the flag that arms it
	// closeOrCount closes one board's open jobs or, unarmed, counts them. Its statement
	// re-validates board_health: the board can recover after the list was read.
	closeOrCount func(ctx context.Context, ref boardRef) (int64, error)
}

// closeBoards walks the listed boards, oldest evidence first, until it has closed on maxBoards.
func (p pass) closeBoards(ctx context.Context, q *db.Queries, refs []boardRef, maxBoards int) (closeReport, error) {
	registry := sources.Taxonomy()
	var report closeReport
	closedOn := 0
	for _, ref := range refs {
		if closedOn == maxBoards {
			report.boardsLeft = len(refs) - report.boardsProcessed
			log.Printf("close-chronic-boards: %d more %s board(s) not read: this run has reached its limit of %d boards with jobs to close",
				report.boardsLeft, p.kind, maxBoards)
			break
		}
		report.boardsProcessed++
		if sources.ProbeCloses(registry[ref.provider]) {
			log.Printf("close-chronic-boards: skipping board %s — requires individual posting evidence", ref)
			continue
		}
		ambiguous, err := isRegionAmbiguous(ctx, q, ref)
		if err != nil {
			return report, err
		}
		if ambiguous {
			report.boardsSkippedAmbiguous++
			logAmbiguousSkip(p.kind, ref)
			continue
		}
		n, err := p.closeOrCount(ctx, ref)
		if err != nil {
			return report, err
		}
		if n == 0 {
			continue // drained by an earlier run
		}
		closedOn++
		report.jobsAffected += n
		logBoardAction(p.kind, ref, n, p.apply, p.applyFlag)
	}
	return report, nil
}

// closeChronicBoards lists the boards (or boardless providers) with no successful crawl for at
// least closeWindowDays, and for each either closes its open jobs (apply) or counts how many
// would close (dry run), never both in one call. A board with `board == ""` is a boardless
// provider's own health record and routes to the source-scoped close/count, since it stands for
// the provider's whole catalogue.
func closeChronicBoards(ctx context.Context, q *db.Queries, closeWindowDays int32, maxBoards int, apply bool) (closeReport, error) {
	ageWindow := pgtype.Interval{Days: closeWindowDays, Valid: true}
	rows, err := q.ListChronicBoards(ctx, db.ListChronicBoardsParams{
		AgeWindow: ageWindow,
		MaxBoards: math.MaxInt32, // all of them: see maxBoardsClosedPerRun
	})
	if err != nil {
		return closeReport{}, err
	}
	refs := make([]boardRef, len(rows))
	for i, r := range rows {
		refs[i] = boardRef{provider: r.Provider, board: r.Board}
	}
	return pass{
		kind: "chronic", apply: apply, applyFlag: "--apply",
		closeOrCount: func(ctx context.Context, ref boardRef) (int64, error) {
			return closeOrCountOneBoard(ctx, q, ref, ageWindow, apply)
		},
	}.closeBoards(ctx, q, refs, maxBoards)
}

// closeBoardGoneBoards handles only boards whose adapter returned ErrBoardGone on three or more
// consecutive runs spanning closeWindowDays, while another board from the provider succeeded
// in the last 48 hours. It is separate from the generic unreachable pass so the evidence and
// close reason remain explicit, and separately armed by --apply-board-gone.
func closeBoardGoneBoards(ctx context.Context, q *db.Queries, closeWindowDays int32, maxBoards int, apply bool) (closeReport, error) {
	ageWindow := pgtype.Interval{Days: closeWindowDays, Valid: true}
	rows, err := q.ListBoardGoneBoards(ctx, ageWindow)
	if err != nil {
		return closeReport{}, err
	}
	refs := make([]boardRef, len(rows))
	for i, r := range rows {
		refs[i] = boardRef{r.Provider, r.Board, r.Region}
	}
	return pass{
		kind: "board-gone", apply: apply, applyFlag: "--apply-board-gone",
		closeOrCount: func(ctx context.Context, ref boardRef) (int64, error) {
			return closeOrCountOneBoardGone(ctx, q, ref, ageWindow, apply)
		},
	}.closeBoards(ctx, q, refs, maxBoards)
}

// closeOrCountOneBoardGone closes (or, without apply, counts) one confirmed-gone row's jobs.
func closeOrCountOneBoardGone(ctx context.Context, q *db.Queries, ref boardRef, ageWindow pgtype.Interval, apply bool) (int64, error) {
	pattern := externalid.BoardPattern(ref.board)
	if apply {
		return q.CloseBoardGoneJobs(ctx, db.CloseBoardGoneJobsParams{
			Source: ref.provider, BoardPattern: pattern, Board: ref.board, Region: ref.region, AgeWindow: ageWindow,
		})
	}
	return q.CountBoardGoneJobs(ctx, db.CountBoardGoneJobsParams{
		Source: ref.provider, BoardPattern: pattern, Board: ref.board, Region: ref.region, AgeWindow: ageWindow,
	})
}

// closeOrCountOneBoard closes (or, without apply, counts) one chronic row's jobs. ageWindow is
// passed to the query, which re-validates board_health's current state: the board can recover
// between the earlier ListChronicBoards read and this call (see CloseChronicBoardJobs).
func closeOrCountOneBoard(ctx context.Context, q *db.Queries, ref boardRef, ageWindow pgtype.Interval, apply bool) (int64, error) {
	if ref.board == "" {
		if apply {
			return q.CloseChronicProviderJobs(ctx, db.CloseChronicProviderJobsParams{Source: ref.provider, AgeWindow: ageWindow})
		}
		return q.CountChronicProviderJobs(ctx, db.CountChronicProviderJobsParams{Source: ref.provider, AgeWindow: ageWindow})
	}
	pattern := externalid.BoardPattern(ref.board)
	if apply {
		return q.CloseChronicBoardJobs(ctx, db.CloseChronicBoardJobsParams{
			Source: ref.provider, BoardPattern: pattern, Board: ref.board, AgeWindow: ageWindow,
		})
	}
	return q.CountChronicBoardJobs(ctx, db.CountChronicBoardJobsParams{
		Source: ref.provider, BoardPattern: pattern, Board: ref.board, AgeWindow: ageWindow,
	})
}
