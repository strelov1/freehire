package main

import (
	"context"
	"errors"
	"testing"

	"github.com/strelov1/freehire/internal/ingest/boardcatalog"
)

func TestProbeVerdict(t *testing.T) {
	tests := []struct {
		name                                                      string
		candidates, kept, failures, mismatches, refused, answered int
		wantExit                                                  int
		wantStop                                                  bool
		wantMsg                                                   string
	}{
		{name: "every probe failed", candidates: 5, failures: 5, wantExit: 1, wantStop: true,
			wantMsg: "harvest-boards: all 5 probes failed"},
		{name: "one failure among many", candidates: 5, kept: 2, failures: 1},
		{name: "failures leaving nothing live are not all-failed", candidates: 5, failures: 4, wantStop: true},
		{name: "single mismatch is the gate working", candidates: 3, mismatches: 1, wantStop: true},
		{name: "two mismatches and nothing kept", candidates: 3, mismatches: 2, wantExit: 1, wantStop: true,
			wantMsg: "harvest-boards: every live board (2) disagreed with what its seed expected"},
		{name: "mismatches beside kept boards", candidates: 5, kept: 1, mismatches: 2},
		{name: "refusal dominated", candidates: 5, kept: 1, refused: 3, answered: 2, wantExit: 1, wantStop: true,
			wantMsg: "harvest-boards: 3 requests refused against 2 answered — the platform is " +
				"rate-limiting this run; nothing written. Retry later, or lower -pace"},
		{name: "refusal outranks all-failed", candidates: 4, failures: 4, refused: 1, answered: 0, wantExit: 1, wantStop: true,
			wantMsg: "harvest-boards: 1 requests refused against 0 answered — the platform is " +
				"rate-limiting this run; nothing written. Retry later, or lower -pace"},
		{name: "some refusals but mostly answered", candidates: 5, kept: 1, refused: 2, answered: 8},
		{name: "nothing new", candidates: 4, wantStop: true},
		{name: "no candidates", wantStop: true},
		{name: "clean run with live boards", candidates: 5, kept: 3},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			exit, stop, msg := probeVerdict(tc.candidates, tc.kept, tc.failures, tc.mismatches, tc.refused, tc.answered)
			if exit != tc.wantExit || stop != tc.wantStop || msg != tc.wantMsg {
				t.Fatalf("probeVerdict = (%d, %v, %q), want (%d, %v, %q)",
					exit, stop, msg, tc.wantExit, tc.wantStop, tc.wantMsg)
			}
		})
	}
}

// fakeRepo is a boardcatalog.Repository whose InsertRow answers with the status it is given, or
// with the configured error, and counts its calls.
type fakeRepo struct {
	insertCalls int
	insertErr   error
	inserted    []boardcatalog.InsertInput
}

func (f *fakeRepo) InsertRow(_ context.Context, in boardcatalog.InsertInput, status boardcatalog.Status, reason string) (boardcatalog.Board, error) {
	f.insertCalls++
	f.inserted = append(f.inserted, in)
	if f.insertErr != nil {
		return boardcatalog.Board{}, f.insertErr
	}
	return boardcatalog.Board{Provider: in.Provider, Board: in.Board, Company: in.Company,
		Status: status, RejectedReason: reason}, nil
}

func (f *fakeRepo) Activate(context.Context, string, string, string) (bool, error) {
	return false, nil
}

func (f *fakeRepo) Retire(context.Context, string, string, string) (boardcatalog.Retirement, error) {
	return boardcatalog.Retirement{}, nil
}

func (f *fakeRepo) ListActiveForProvider(context.Context, string) ([]boardcatalog.Board, error) {
	return nil, nil
}

func (f *fakeRepo) ListBySubmitter(context.Context, int64) ([]boardcatalog.Board, error) {
	return nil, nil
}

func TestAddBoardsStopsAtTheFirstRejectedRow(t *testing.T) {
	repo := &fakeRepo{}
	kept := []entry{{Company: "Acme", Board: "acme"}, {Company: "Beta", Board: "beta"}}
	// A provider missing from the registry makes validation reject every board.
	if got := addBoards(context.Background(), repo, "no-such-provider", "", kept); got != 1 {
		t.Fatalf("addBoards = %d, want 1", got)
	}
	if repo.insertCalls != 1 {
		t.Fatalf("InsertRow calls = %d, want 1: a rejected row must stop the run", repo.insertCalls)
	}
}

func TestAddBoardsCountsADuplicateAndKeepsGoing(t *testing.T) {
	repo := &fakeRepo{insertErr: boardcatalog.ErrDuplicateBoard}
	kept := []entry{{Company: "Acme", Board: "acme"}, {Company: "Beta", Board: "beta"}}
	if got := addBoards(context.Background(), repo, "greenhouse", "", kept); got != 0 {
		t.Fatalf("addBoards = %d, want 0", got)
	}
	if repo.insertCalls != 2 {
		t.Fatalf("InsertRow calls = %d, want 2", repo.insertCalls)
	}
}

func TestAddBoardsFailsOnAPersistenceError(t *testing.T) {
	repo := &fakeRepo{insertErr: errors.New("connection reset")}
	kept := []entry{{Company: "Acme", Board: "acme"}, {Company: "Beta", Board: "beta"}}
	if got := addBoards(context.Background(), repo, "greenhouse", "", kept); got != 1 {
		t.Fatalf("addBoards = %d, want 1", got)
	}
	if repo.insertCalls != 1 {
		t.Fatalf("InsertRow calls = %d, want 1", repo.insertCalls)
	}
}

func TestAddBoardsStoresValidBoardsAsPending(t *testing.T) {
	repo := &fakeRepo{}
	kept := []entry{{Company: "Acme", Board: "acme"}, {Company: "Beta", Board: "beta"}}
	if got := addBoards(context.Background(), repo, "greenhouse", "", kept); got != 0 {
		t.Fatalf("addBoards = %d, want 0", got)
	}
	if repo.insertCalls != 2 {
		t.Fatalf("InsertRow calls = %d, want 2", repo.insertCalls)
	}
}
