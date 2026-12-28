package main

import (
	"context"
	"log"
	"maps"
	"slices"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/strelov1/freehire/internal/dict/vocab"
	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/externalid"
)

// closeEmptyFeedBoards lists the boards board_health proves are reachable-but-empty for at least
// closeWindowDays, and for each either closes its open jobs (apply) or counts how many would
// close (dry run), never both in one call, so a dry run writes nothing.
//
// Twin of closeChronicBoards for the case it cannot see: a board whose crawls all SUCCEED with
// zero results shows consecutive_failures = 0, so neither the per-run sweep nor the chronic net
// reaches its stale postings (migration 0158).
//
// Kept separate rather than one function with a predicate flag: what each pass proves differs,
// and a flag would put the two safety nets' evidence one boolean apart.
func closeEmptyFeedBoards(ctx context.Context, q *db.Queries, closeWindowDays int32, maxBoards int, apply bool) (closeReport, error) {
	ageWindow := pgtype.Interval{Days: closeWindowDays, Valid: true}
	rows, err := q.ListEmptyFeedBoards(ctx, ageWindow)
	if err != nil {
		return closeReport{}, err
	}
	refs := make([]boardRef, len(rows))
	for i, r := range rows {
		refs[i] = boardRef{provider: r.Provider, board: r.Board}
	}
	proven, silent, err := splitSilentSources(ctx, q, refs)
	if err != nil {
		return closeReport{}, err
	}
	report, err := pass{
		kind: "empty-feed", apply: apply, applyFlag: "--apply-empty-feed",
		closeOrCount: func(ctx context.Context, ref boardRef) (int64, error) {
			return closeOrCountOneEmptyFeedBoard(ctx, q, ref, ageWindow, apply)
		},
	}.closeBoards(ctx, q, proven, maxBoards)
	if err != nil {
		return report, err
	}
	report.silentSources, err = reportSilentSources(ctx, q, silent, ageWindow)
	return report, err
}

// splitSilentSources separates the boards of every source no board of which yields any more
// (ListYieldingProviders) from the boards whose emptiness proves something.
//
// An empty board is evidence only while its adapter still reads the source. An adapter whose site
// changed answers the same clean zero for every board: avito moved its vacancies to new URLs on
// 2026-11-23 and was crawled "successfully" for a month with its postings live. A person has to
// tell that from an emptied source, so its jobs stay open and are reported.
//
// Regional twins of one adapter vouch for each other (vocab.SourceFamilyOf): an emptied WhatJobs
// market still closes.
func splitSilentSources(ctx context.Context, q *db.Queries, refs []boardRef) (proven, silent []boardRef, err error) {
	providers, err := q.ListYieldingProviders(ctx)
	if err != nil {
		return nil, nil, err
	}
	yielding := make(map[string]bool, len(providers))
	for _, provider := range providers {
		yielding[vocab.SourceFamilyOf(provider)] = true
	}
	for _, ref := range refs {
		if yielding[vocab.SourceFamilyOf(ref.provider)] {
			proven = append(proven, ref)
		} else {
			silent = append(silent, ref)
		}
	}
	return proven, silent, nil
}

// reportSilentSources logs and returns the open jobs left on the silent sources' boards, by source.
func reportSilentSources(ctx context.Context, q *db.Queries, refs []boardRef, ageWindow pgtype.Interval) (map[string]int64, error) {
	jobs := make(map[string]int64)
	counted := make(map[boardRef]bool)
	for _, ref := range refs {
		if counted[ref] {
			continue // the same board in another region: one set of external ids
		}
		counted[ref] = true
		n, err := closeOrCountOneEmptyFeedBoard(ctx, q, ref, ageWindow, false)
		if err != nil {
			return nil, err
		}
		if n > 0 {
			jobs[ref.provider] += n
		}
	}
	for _, source := range slices.Sorted(maps.Keys(jobs)) {
		log.Printf("close-chronic-boards: leaving %d open job(s) of %s: no board of this source has yielded a posting for a week, "+
			"so its adapter may have stopped reading it. Check the site, then fix the adapter or retire the board", jobs[source], source)
	}
	return jobs, nil
}

// closeOrCountOneEmptyFeedBoard closes (or, without apply, counts) one empty-feed row's jobs.
//
// ageWindow is passed to the query, which re-validates board_health's current state before
// touching anything: the row was read by an earlier query, and one crawl in the gap makes the
// board live again.
func closeOrCountOneEmptyFeedBoard(ctx context.Context, q *db.Queries, ref boardRef, ageWindow pgtype.Interval, apply bool) (int64, error) {
	pattern := externalid.BoardPattern(ref.board)
	if apply {
		return q.CloseEmptyFeedBoardJobs(ctx, db.CloseEmptyFeedBoardJobsParams{
			Source: ref.provider, BoardPattern: pattern, Board: ref.board, AgeWindow: ageWindow,
		})
	}
	return q.CountEmptyFeedBoardJobs(ctx, db.CountEmptyFeedBoardJobsParams{
		Source: ref.provider, BoardPattern: pattern, Board: ref.board, AgeWindow: ageWindow,
	})
}
