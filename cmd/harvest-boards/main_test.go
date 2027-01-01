package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/strelov1/freehire/internal/ingest/boardcatalog"
)

// failingResolver is a seedResolver that fails for every token but the ones in boards, where an
// entry of "" is a token that names no board.
type failingResolver struct {
	prober
	boards map[string]string
}

func (r failingResolver) resolveSeed(_ context.Context, _ httpClient, token string) (string, error) {
	b, ok := r.boards[token]
	if !ok {
		return "", errors.New("status 403")
	}
	return b, nil
}

func TestResolveCandidatesFailsWhenNoSeedResolves(t *testing.T) {
	seed := filepath.Join(t.TempDir(), "seed.json")
	if err := os.WriteFile(seed, []byte(`["one","two"]`), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name       string
		boards     map[string]string
		wantBoards []string
		wantFailed int
		wantErr    string
	}{
		{name: "every seed fails", wantFailed: 2,
			wantErr: "no seed resolved: 2 of 2 resolutions failed"},
		{name: "one fails and the other names no board", boards: map[string]string{"one": ""}, wantFailed: 1,
			wantErr: "no seed resolved: 1 of 2 resolutions failed"},
		{name: "one of two fails", boards: map[string]string{"one": "acme"},
			wantBoards: []string{"acme"}, wantFailed: 1},
		{name: "no seed names a board", boards: map[string]string{"one": "", "two": ""}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			boards, _, failed, err := resolveCandidates(context.Background(), failingResolver{boards: tc.boards}, nil, seed)
			var gotErr string
			if err != nil {
				gotErr = err.Error()
			}
			if !slices.Equal(boards, tc.wantBoards) || failed != tc.wantFailed || gotErr != tc.wantErr {
				t.Errorf("resolveCandidates = (%v, failed %d, %q), want (%v, failed %d, %q)",
					boards, failed, gotErr, tc.wantBoards, tc.wantFailed, tc.wantErr)
			}
		})
	}
}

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

func TestAddBoardsCountsABoardAlreadyCoveredAndKeepsGoing(t *testing.T) {
	for _, covered := range []error{boardcatalog.ErrDuplicateBoard, fmt.Errorf("%w: acme/CX_1", boardcatalog.ErrRepeatedBoard)} {
		repo := &fakeRepo{insertErr: covered}
		kept := []entry{{Company: "Acme", Board: "acme"}, {Company: "Beta", Board: "beta"}}
		if got := addBoards(context.Background(), repo, "greenhouse", "", kept); got != 0 {
			t.Fatalf("%v: addBoards = %d, want 0", covered, got)
		}
		if repo.insertCalls != 2 {
			t.Fatalf("%v: InsertRow calls = %d, want 2", covered, repo.insertCalls)
		}
	}
}

// A brand site that enters before the site it repeats would not be seen as a repeat.
func TestAddBoardsAddsTheLongestListFirst(t *testing.T) {
	repo := &fakeRepo{}
	kept := []entry{{Company: "Acme", Board: "brand", Jobs: 3}, {Company: "Acme", Board: "main", Jobs: 40}, {Company: "Acme", Board: "other", Jobs: 3}}
	addBoards(context.Background(), repo, "greenhouse", "", kept)
	var order []string
	for _, in := range repo.inserted {
		order = append(order, in.Board)
	}
	if want := []string{"main", "brand", "other"}; !slices.Equal(order, want) {
		t.Errorf("added in order %v, want %v", order, want)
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
