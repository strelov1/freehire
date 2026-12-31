//go:build integration

package savedsearch_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/strelov1/freehire/internal/platform/testdb"
)

// Migration 0361 gives whoever chose `finance` or `c_level` the values split from them. The template
// database already ran it over nothing, so the test seeds the old choices and runs the file again, as
// the deploy did over the real rows. The second run is a repeat, which must change nothing.
func TestFilterSplitMigration_KeepsStoredChoices(t *testing.T) {
	pool := testdb.Pool(t)
	ctx := context.Background()

	ten := strings.Split("finance,backend,frontend,fullstack,mobile,devops,sre,security,qa,data", ",")
	everyLevel := strings.Split("intern,junior,middle,senior,lead,staff,principal,c_level", ",")
	profiles := []struct{ roles, wantRoles, levels, wantLevels []string }{
		{roles: []string{"finance"}, wantRoles: []string{"finance", "financial_services"}},
		{roles: []string{"sales", "finance", "legal"}, wantRoles: []string{"sales", "finance", "financial_services", "legal"}},
		{roles: ten, wantRoles: ten},
		{levels: []string{"lead", "c_level"}, wantLevels: []string{"lead", "head", "director", "vp", "c_level"}},
		{levels: everyLevel, wantLevels: append(slices.Clone(everyLevel[:7]), "head", "director", "vp", "c_level")},
		{
			roles: []string{"finance"}, wantRoles: []string{"finance", "financial_services"},
			levels: []string{"c_level"}, wantLevels: []string{"head", "director", "vp", "c_level"},
		},
		{roles: []string{"sales"}, wantRoles: []string{"sales"}, levels: []string{"senior"}, wantLevels: []string{"senior"}},
		// Someone who already tells the levels apart is left alone.
		{levels: []string{"vp", "c_level"}, wantLevels: []string{"vp", "c_level"}},
	}
	long := "category=finance&seniority=c_level&q=" + strings.Repeat("x", 3950)
	longRepeated := strings.Repeat("category=finance&", 4) + "q=" + strings.Repeat("x", 3880)
	searches := []struct {
		before, after string
		derived       bool
	}{
		{before: "category=finance", after: "category=finance%2Cfinancial_services"},
		{
			before: "work_mode=remote&category=sales%2Cfinance%2Clegal&seniority=lead%2Cc_level&skills=sql",
			after:  "work_mode=remote&category=sales%2Cfinance%2Cfinancial_services%2Clegal&seniority=lead%2Chead%2Cdirector%2Cvp%2Cc_level&skills=sql",
		},
		{before: "category=finance,legal", after: "category=finance%2Cfinancial_services,legal"},
		{before: "category=sales&category=finance", after: "category=sales&category=finance%2Cfinancial_services"},
		{before: "seniority=c_level,senior", after: "seniority=head%2Cdirector%2Cvp%2Cc_level,senior"},
		{
			before: "category_exclude=finance&seniority_exclude=c_level&q=finance",
			after:  "category_exclude=finance%2Cfinancial_services&seniority_exclude=head%2Cdirector%2Cvp%2Cc_level&q=finance",
		},
		{before: "q=finance&skills=c_level", after: "q=finance&skills=c_level"},
		// The alert of a full profile keeps finding what it did, until the profile is saved again.
		{
			before: "category=" + strings.Join(ten, "%2C"), derived: true,
			after: "category=finance%2Cfinancial_services%2C" + strings.Join(ten[1:], "%2C"),
		},
		// One posting has one category: both values at once would match nothing.
		{before: "category=finance&category_mode=and", after: "category=finance&category_mode=and"},
		{
			before: "seniority=c_level&seniority_mode=and&category_exclude=finance&category_mode=and",
			after:  "seniority=c_level&seniority_mode=and&category_exclude=finance%2Cfinancial_services&category_mode=and",
		},
		// Someone who already tells the two apart is left alone.
		{before: "category=finance&category_exclude=financial_services", after: "category=finance&category_exclude=financial_services"},
		{before: "seniority=vp%2Cc_level", after: "seniority=vp%2Cc_level"},
		{before: long, after: long},
		{before: longRepeated, after: longRepeated},
	}

	seeded := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	orEmpty := func(s []string) []string { return append([]string{}, s...) }
	users := make([]int64, len(profiles))
	for i, p := range profiles {
		users[i] = testdb.User(t, pool, fmt.Sprintf("p%d@example.test", i))
		testdb.Exec(t, pool, `INSERT INTO user_profiles (user_id, specializations, skills, seniorities, updated_at) VALUES ($1, $2, '{}', $3, $4)`,
			users[i], orEmpty(p.roles), orEmpty(p.levels), seeded)
	}
	for i, s := range searches {
		testdb.Exec(t, pool, `INSERT INTO saved_searches (user_id, name, query, derived_from_profile, query_revision, updated_at) VALUES ($1, $2, $3, $4, 7, $5)`,
			users[0], fmt.Sprint(i), s.before, s.derived, seeded)
	}

	sql := filterSplitMigration(t)
	for _, run := range []string{"first run", "repeat"} {
		testdb.Exec(t, pool, sql)
		for i, p := range profiles {
			var roles, levels []string
			var updated time.Time
			if err := pool.QueryRow(ctx, `SELECT specializations, seniorities, updated_at FROM user_profiles WHERE user_id = $1`, users[i]).
				Scan(&roles, &levels, &updated); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(roles, p.wantRoles) || !slices.Equal(levels, p.wantLevels) {
				t.Errorf("%s: profile %v %v became %v %v, want %v %v", run, p.roles, p.levels, roles, levels, p.wantRoles, p.wantLevels)
			}
			// A reader that holds the old version must notice, and nobody else's version moves.
			changed := !slices.Equal(p.roles, p.wantRoles) || !slices.Equal(p.levels, p.wantLevels)
			if moved := !updated.Equal(seeded); moved != changed {
				t.Errorf("%s: profile %v %v: updated_at moved = %v, want %v", run, p.roles, p.levels, moved, changed)
			}
		}
		for i, s := range searches {
			var got string
			if err := pool.QueryRow(ctx, `SELECT query FROM saved_searches WHERE name = $1`, fmt.Sprint(i)).Scan(&got); err != nil {
				t.Fatal(err)
			}
			if got != s.after {
				t.Errorf("%s: search %q became %q, want %q", run, s.before, got, s.after)
			}
		}
	}

	// Not an edit by the user: a match waiting for its digest stays one.
	var edited int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM saved_searches WHERE query_revision <> 7 OR updated_at <> $1`, seeded).Scan(&edited); err != nil {
		t.Fatal(err)
	}
	if edited != 0 {
		t.Errorf("%d searches look edited by the user", edited)
	}
}

// The owner may save the search while the file waits for its row: the file widens what they saved.
func TestFilterSplitMigration_WidensAConcurrentEdit(t *testing.T) {
	pool := testdb.Pool(t)
	ctx := context.Background()
	user := testdb.User(t, pool, "editor@example.test")
	testdb.Exec(t, pool, `INSERT INTO saved_searches (user_id, name, query) VALUES ($1, 'mine', 'category=finance&q=old')`, user)

	edit, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = edit.Rollback(ctx) }()
	if _, err := edit.Exec(ctx, `UPDATE saved_searches SET query = 'category=finance&q=new' WHERE user_id = $1`, user); err != nil {
		t.Fatal(err)
	}
	sql := filterSplitMigration(t)
	done := make(chan error, 1)
	go func() {
		_, err := pool.Exec(ctx, sql)
		done <- err
	}()
	for waiting, deadline := false, time.Now().Add(10*time.Second); !waiting; time.Sleep(20 * time.Millisecond) {
		if err := pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock')`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if !waiting && time.Now().After(deadline) {
			t.Fatal("the migration never waited for the edited row")
		}
	}
	if err := edit.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}

	var got string
	if err := pool.QueryRow(ctx, `SELECT query FROM saved_searches WHERE user_id = $1`, user).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if want := "category=finance%2Cfinancial_services&q=new"; got != want {
		t.Errorf("the edited search became %q, want %q", got, want)
	}
}

func filterSplitMigration(t *testing.T) string {
	t.Helper()
	sql, err := os.ReadFile(filepath.Join("..", "..", "..", "migrations", "0361_split_filters_keep_followers.sql"))
	if err != nil {
		t.Fatal(err)
	}
	return string(sql)
}
