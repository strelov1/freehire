package main

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/strelov1/freehire/internal/ingest/boardcatalog"
	"github.com/strelov1/freehire/internal/ingest/sources"
	"github.com/strelov1/freehire/internal/job/qualityaudit"
	"github.com/strelov1/freehire/internal/platform/db"
)

type fakeSuccessorQueries struct {
	chronic []db.ListChronicBoardsRow
	urls    map[string]string // provider/board pattern -> latest URL
	catalog map[string]db.Board
}

func (f fakeSuccessorQueries) ListChronicBoards(context.Context, db.ListChronicBoardsParams) ([]db.ListChronicBoardsRow, error) {
	return f.chronic, nil
}

func (f fakeSuccessorQueries) SuccessorAuditBoardJobs(_ context.Context, p db.SuccessorAuditBoardJobsParams) (db.SuccessorAuditBoardJobsRow, error) {
	return db.SuccessorAuditBoardJobsRow{OpenJobs: 3, LatestUrl: f.urls[p.Source+"/"+p.BoardPattern]}, nil
}

func (f fakeSuccessorQueries) GetBoardForResolve(_ context.Context, p db.GetBoardForResolveParams) (db.Board, error) {
	b, ok := f.catalog[p.Provider+"/"+p.Board]
	if !ok {
		return db.Board{}, pgx.ErrNoRows
	}
	return b, nil
}

// fakeProber moves every board it is handed to jibe/<board>.example, and records what it got.
type fakeProber struct{ got []qualityaudit.ChronicBoard }

func (p *fakeProber) Run(_ context.Context, boards []qualityaudit.ChronicBoard) []qualityaudit.Move {
	p.got = boards
	moves := make([]qualityaudit.Move, 0, len(boards))
	for _, b := range boards {
		moves = append(moves, qualityaudit.Move{Board: b, SuccessorProvider: "jibe", SuccessorBoard: b.Board + ".example"})
	}
	return moves
}

func TestFindSuccessorsResolvesCatalogue(t *testing.T) {
	q := fakeSuccessorQueries{
		chronic: []db.ListChronicBoardsRow{
			{Provider: "icims", Board: "acme", Total: 4},
			{Provider: "icims", Board: "beta", Total: 4},
			{Provider: "icims", Board: "nourl", Total: 4},
			{Provider: "adzuna", Board: "", Total: 4},
			{Provider: "jibe", Board: "Beta.example", Total: 4},
		},
		urls: map[string]string{
			"icims/acme:%": "https://careers-acme.icims.com/jobs/1/x/job",
			"icims/beta:%": "https://careers-beta.icims.com/jobs/2/y/job",
		},
		catalog: map[string]db.Board{
			"icims/acme":        {Company: "Acme", Status: "active"},
			"icims/beta":        {Company: "Beta", Status: "active"},
			"jibe/beta.example": {Company: "Beta", Status: "active"},
		},
	}
	prober := &fakeProber{}
	report, err := findSuccessors(context.Background(), q, prober, 7, 10)
	if err != nil {
		t.Fatal(err)
	}
	if report.Chronic != 4 || report.Probed != 2 || len(prober.got) != 2 {
		t.Fatalf("chronic=%d probed=%d handed=%d, want 4/2/2", report.Chronic, report.Probed, len(prober.got))
	}
	for _, m := range report.Moves {
		if m.SuccessorChronic != (m.Board == "beta") {
			t.Fatalf("%s: successor_chronic = %v", m.Board, m.SuccessorChronic)
		}
	}
	status := map[string]string{}
	for _, m := range report.Moves {
		status[m.Board] = m.SuccessorStatus
		if m.OpenJobs != 3 || m.Company == "" {
			t.Fatalf("move %+v lost the old board's details", m)
		}
	}
	if status["acme"] != "absent" || status["beta"] != "active" {
		t.Fatalf("successor statuses = %v, want acme absent, beta active", status)
	}
}

// recordingQueries records the boards whose postings were read.
type recordingQueries struct {
	fakeSuccessorQueries
	read []string
}

func (q *recordingQueries) SuccessorAuditBoardJobs(ctx context.Context, p db.SuccessorAuditBoardJobsParams) (db.SuccessorAuditBoardJobsRow, error) {
	q.read = append(q.read, p.Source+"/"+p.BoardPattern)
	return q.fakeSuccessorQueries.SuccessorAuditBoardJobs(ctx, p)
}

// Reading an aggregator's keyword board is what kept a run from ever probing one (#5859).
func TestFindSuccessorsReadsNoAggregatorBoard(t *testing.T) {
	q := &recordingQueries{fakeSuccessorQueries: fakeSuccessorQueries{
		chronic: []db.ListChronicBoardsRow{
			{Provider: "jobleads", Board: "Frontend Developer", Region: "de", Total: 3},
			{Provider: "jobleads", Board: "Frontend Developer", Region: "us", Total: 3},
			{Provider: "icims", Board: "acme", Total: 3},
		},
		urls: map[string]string{"icims/acme:%": "https://careers-acme.icims.com/jobs/1/x/job"},
	}}
	prober := &fakeProber{}
	if _, err := findSuccessors(context.Background(), q, prober, 7, 10); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(q.read, []string{"icims/acme:%"}) || len(prober.got) != 1 {
		t.Fatalf("read %v, probed %d, want only icims/acme", q.read, len(prober.got))
	}
}

func TestNameBoard(t *testing.T) {
	jibe, _ := url.Parse("https://talentconnect.example.org/acme/jobs")
	if p, b, ok := nameBoard(jibe, `<link href="/jibeapply/assets/app.css">`); !ok || p != "jibe" || b != "talentconnect.example.org" {
		t.Fatalf("self-hosted jibe = %s/%s %v", p, b, ok)
	}
	if _, _, ok := nameBoard(jibe, ""); ok {
		t.Fatal("an empty body must not name a self-hosted site")
	}
	lever, _ := url.Parse("https://jobs.lever.co/acme")
	if p, b, ok := nameBoard(lever, ""); !ok || p != "lever" || b != "acme" {
		t.Fatalf("lever = %s/%s %v", p, b, ok)
	}
}

type fakeApplier struct {
	retired []string
	stale   map[string]bool // boards that no longer qualify at the write
}

func (f *fakeApplier) RetireIfStillMoved(_ context.Context, m successorMove) (boardcatalog.Retirement, bool, error) {
	if f.stale[m.Board] {
		return boardcatalog.Retirement{}, false, nil
	}
	f.retired = append(f.retired, m.Provider+"/"+m.Board)
	return boardcatalog.Retirement{Retired: true, Closed: 4}, true, nil
}

func movesFixture() successorReport {
	return successorReport{Moves: []successorMove{
		{Provider: "trakstar", Board: "old", SuccessorProvider: "trakstar", SuccessorBoard: "new", SuccessorStatus: "active", LastError: "GET https://old.hire.trakstar.com/jobfeeds/old: status 404"},
		{Provider: "trakstar", Board: "sick", SuccessorProvider: "trakstar", SuccessorBoard: "alsosick", SuccessorStatus: "active", SuccessorChronic: true, LastError: "status 404"},
		{Provider: "icims", Board: "acme", SuccessorProvider: "jibe", SuccessorBoard: "talent.acme.com", SuccessorStatus: "active", LastError: "status 404"},
		{Provider: "pandape", Board: "a", SuccessorProvider: "pandape", SuccessorBoard: "b", SuccessorStatus: "absent", LastError: "board no longer exists on the platform"},
		{Provider: "careerplug", Board: "franchise", SuccessorProvider: "careerplug", SuccessorBoard: "network", SuccessorStatus: "active", LastError: "GET https://franchise.careerplug.com/jobs: WAF challenge"},
		{Provider: "pandape", Board: "x", SuccessorProvider: "pandape", SuccessorBoard: "y", SuccessorStatus: "active", LastError: `pandape: board "x": board no longer exists on the platform`},
		{Provider: "pandape", Board: "renamed", SuccessorProvider: "pandape", SuccessorBoard: "z", SuccessorStatus: "active", LastError: fmt.Sprintf(`pandape: board "renamed": %v: https://z.pandape.infojobs.com.br/`, sources.ErrBoardMoved)},
		{Provider: "softgarden", Board: "recovered", SuccessorProvider: "softgarden", SuccessorBoard: "z", SuccessorStatus: "active", LastError: "lookup kariera.example: no such host"},
	}}
}

// Only a same-provider move to an active, healthy successor, off a board the platform says is
// gone, is retired; one that no longer holds at the write is left alone.
func TestApplyMovesRetiresOnlyRenamedTenants(t *testing.T) {
	report := movesFixture()
	applier := &fakeApplier{stale: map[string]bool{"recovered": true}}
	if err := applyMoves(context.Background(), applier, &report, 100, true); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(applier.retired, " "); got != "trakstar/old pandape/x pandape/renamed" {
		t.Fatalf("retired %q, want trakstar/old pandape/x pandape/renamed", got)
	}
	for _, m := range report.Moves {
		want := m.Board == "old" || m.Board == "x" || m.Board == "renamed"
		if m.Retired != want || (want && m.ClosedJobs != 4) {
			t.Fatalf("%s: retired=%v closed=%d", m.Board, m.Retired, m.ClosedJobs)
		}
	}
}

func TestApplyMovesCapAndDryRun(t *testing.T) {
	report := movesFixture()
	capped := &fakeApplier{}
	if err := applyMoves(context.Background(), capped, &report, 1, true); err != nil {
		t.Fatal(err)
	}
	if len(capped.retired) != 1 {
		t.Fatalf("cap 1 retired %v", capped.retired)
	}
	report = movesFixture()
	dry := &fakeApplier{}
	if err := applyMoves(context.Background(), dry, &report, 100, false); err != nil || len(dry.retired) != 0 {
		t.Fatalf("dry run retired %v (err %v)", dry.retired, err)
	}
}
