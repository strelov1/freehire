package db

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestEveryLastActivityReadsTheSharedFunction pins the one rule behind every
// last_activity_at to a single definition: application_last_activity (0324).
//
// Six statements compute it (the board, the drawer, the orphaned rows, the follow-up
// match, the nudge's re-check before send, the ghost signal), and for a long while each
// spelled the rule out for itself. They drifted: the employer input was first added to
// only two of them, which left the nudge re-check calling an application silent that the
// match had seen answered; later the weekly digest read mail by application_id where the
// board read it by job_id. A statement that rebuilds the rule inline fails here, so the
// next reader starts from the function instead of from a copy.
func TestEveryLastActivityReadsTheSharedFunction(t *testing.T) {
	const queryDir = "queries"
	entries, err := os.ReadDir(queryDir)
	if err != nil {
		t.Fatalf("read %s: %v", queryDir, err)
	}
	var checked int
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}
		path := filepath.Join(queryDir, entry.Name())
		src, err := os.ReadFile(filepath.Clean(path))
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		for _, stmt := range splitNamedQueries(string(src)) {
			body := stripSQLComments(stmt.body)
			if !strings.Contains(body, "AS last_activity_at") {
				continue
			}
			checked++
			if !strings.Contains(body, "application_last_activity(") {
				t.Errorf("%s: %s computes last_activity_at without application_last_activity — "+
					"it rebuilds the activity clock inline and will drift from the board. "+
					"Read the function, as every other last_activity_at does.", path, stmt.name)
			}
		}
	}
	if checked < 6 {
		t.Fatalf("found %d last_activity_at statements, want at least 6 — has the rule moved?", checked)
	}
}

// TestApplicationLastActivityDefinition pins the inputs of the shared function itself,
// since the statements no longer spell them out. It reads the migration rather than a
// live database so it runs without one; the behaviour is exercised against Postgres in
// last_activity_function_integration_test.go.
func TestApplicationLastActivityDefinition(t *testing.T) {
	src, err := os.ReadFile(filepath.Clean(filepath.Join("..", "..", "..", "migrations", "0324_application_last_activity.sql")))
	if err != nil {
		t.Fatal(err)
	}
	for _, input := range []string{"a.applied_at", "e.job_id = a.job_id", "e.application_id = a.id", "source = 'employer'", "ev.retracted_at IS NULL"} {
		if !strings.Contains(string(src), input) {
			t.Errorf("application_last_activity no longer reads %q — the clock has lost an input; the board, the nudge and the digest all read this", input)
		}
	}
	// The CASE is what keeps a non-application NULL. GREATEST ignores NULL arguments, so
	// dropping it gives a tracked-but-cleared job a clock; an integration test proves that
	// against Postgres, this keeps it from coming back without one.
	if !strings.Contains(string(src), "CASE WHEN a.applied_at IS NOT NULL THEN") {
		t.Error("application_last_activity no longer guards the GREATEST with CASE WHEN a.applied_at IS NOT NULL — " +
			"a row that is not an application would report a clock (ClearJobProgress leaves mail and employer moves behind)")
	}
	for _, stayed := range []string{"followed_up_at", "last_click_at"} {
		if strings.Contains(string(src), stayed) {
			t.Errorf("application_last_activity reads %s — a chase or a CV view is not a reply and must stay out of the clock (0059, 0060)", stayed)
		}
	}
}
