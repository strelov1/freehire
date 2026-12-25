package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/strelov1/freehire/internal/application/viewlog"
)

// The rows must come out in the same order every time. They are built by walking two Go maps and Go
// randomises that walk, while a file an older version left half applied resumes after a key of
// this order (resumeAfterCursor).
//
// This runs the same input many times: an unsorted implementation passes a single
// comparison roughly one time in n!, and fails this.
func TestBuildRowsIsDeterministicallyOrderedByJobID(t *testing.T) {
	counts := map[string]map[string]viewlog.Counts{
		"2026-07-21": {
			"delta": {Total: 4, Page: 4},
			"alpha": {Total: 1, Page: 1},
			"echo":  {Total: 5, Page: 0},
			"bravo": {Total: 2, Page: 2},
		},
		"2026-07-22": {
			"charlie": {Total: 3, Page: 3},
			"alpha":   {Total: 9, Page: 9},
		},
	}
	ids := map[string]int64{
		"alpha": 10, "bravo": 20, "charlie": 30, "delta": 40, "echo": 50,
	}

	want, err := buildRows(counts, ids)
	if err != nil {
		t.Fatal(err)
	}
	if len(want) != 6 {
		t.Fatalf("got %d rows, want 6", len(want))
	}

	for i := 1; i < len(want); i++ {
		if want[i].jobID < want[i-1].jobID {
			t.Fatalf("rows are not ascending by job id: %d before %d", want[i-1].jobID, want[i].jobID)
		}
		if want[i].jobID == want[i-1].jobID && want[i].day.Time.Before(want[i-1].day.Time) {
			t.Fatalf("rows for one job are not ascending by day")
		}
	}

	for run := 0; run < 50; run++ {
		got, err := buildRows(counts, ids)
		if err != nil {
			t.Fatal(err)
		}
		for i := range got {
			if got[i] != want[i] {
				t.Fatalf("run %d differs at index %d: %+v vs %+v", run, i, got[i], want[i])
			}
		}
	}
}

// A slug the catalogue no longer knows is skipped, not carried along as job id 0.
func TestBuildRowsDropsUnresolvedSlugs(t *testing.T) {
	got, err := buildRows(
		map[string]map[string]viewlog.Counts{
			"2026-07-21": {"known": {Total: 3, Page: 2}, "vanished": {Total: 7, Page: 7}},
		},
		map[string]int64{"known": 11},
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].jobID != 11 {
		t.Fatalf("got %+v, want only the known slug", got)
	}
	if got[0].total != 3 || got[0].page != 2 {
		t.Errorf("total/page = %d/%d, want 3/2", got[0].total, got[0].page)
	}
}

func TestBuildRowsRejectsAnUnparseableDay(t *testing.T) {
	if _, err := buildRows(
		map[string]map[string]viewlog.Counts{"not-a-day": {"s": {Total: 1}}},
		map[string]int64{"s": 1},
	); err == nil {
		t.Error("want an error")
	}
}

// The logs can rotate between the signature and the read, and the name then holds another day.
func TestReadFileRefusesAnotherDayUnderTheSameName(t *testing.T) {
	path := filepath.Join(t.TempDir(), "access.log.1")
	if err := os.WriteFile(path, []byte("the day after\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	f := pendingFile{LogFile: viewlog.LogFile{Path: path}, sig: 1}
	if _, err := readFile(context.Background(), nil, f); err == nil || !strings.Contains(err.Error(), "rotated during the run") {
		t.Errorf("err = %v, want the rotation named", err)
	}
}
