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

	"github.com/strelov1/freehire/internal/platform/testdb"
)

// Migration 0359 gives whoever chose `finance` the category split from it. The template database
// already ran it over nothing, so the test seeds the old choices and runs the file again, as the
// deploy did over the real rows. The second run is a repeat, which must change nothing.
func TestFinanceSplitMigration_KeepsStoredChoices(t *testing.T) {
	pool := testdb.Pool(t)
	ctx := context.Background()

	ten := strings.Split("finance,backend,frontend,fullstack,mobile,devops,sre,security,qa,data", ",")
	long := "category=finance&q=" + strings.Repeat("x", 3970)
	longRepeated := strings.Repeat("category=finance&", 4) + "q=" + strings.Repeat("x", 3880)
	and := "category=finance&category_mode=and"
	profiles := []struct{ before, after []string }{
		{[]string{"finance"}, []string{"finance", "financial_services"}},
		{[]string{"sales", "finance", "legal"}, []string{"sales", "finance", "financial_services", "legal"}},
		{[]string{"sales"}, []string{"sales"}},
		{ten, ten},
	}
	searches := []struct {
		before, after string
		derived       bool
	}{
		{before: "category=finance", after: "category=finance%2Cfinancial_services"},
		{
			before: "work_mode=remote&category=sales%2Cfinance%2Clegal&skills=sql",
			after:  "work_mode=remote&category=sales%2Cfinance%2Cfinancial_services%2Clegal&skills=sql",
		},
		{before: "category=finance,legal", after: "category=finance%2Cfinancial_services,legal"},
		{before: "category=sales&category=finance", after: "category=sales&category=finance%2Cfinancial_services"},
		{before: "category_exclude=finance&q=finance", after: "category_exclude=finance%2Cfinancial_services&q=finance"},
		{before: "q=finance&skills=finance", after: "q=finance&skills=finance"},
		{before: "category=legal", after: "category=legal"},
		// The alert of a full profile keeps finding what it did, until the profile is saved again.
		{
			before: "category=" + strings.Join(ten, "%2C"), derived: true,
			after: "category=finance%2Cfinancial_services%2C" + strings.Join(ten[1:], "%2C"),
		},
		{before: and, after: and},
		{before: long, after: long},
		{before: longRepeated, after: longRepeated},
	}

	const untouched = "2026-01-02 03:04:05+00"
	users := make([]int64, len(profiles))
	for i, p := range profiles {
		users[i] = testdb.User(t, pool, fmt.Sprintf("p%d@example.test", i))
		testdb.Exec(t, pool, `INSERT INTO user_profiles (user_id, specializations, skills, updated_at) VALUES ($1, $2, '{}', $3)`,
			users[i], p.before, untouched)
	}
	for i, s := range searches {
		testdb.Exec(t, pool, `INSERT INTO saved_searches (user_id, name, query, derived_from_profile, query_revision, updated_at) VALUES ($1, $2, $3, $4, 7, $5)`,
			users[0], fmt.Sprint(i), s.before, s.derived, untouched)
	}

	sql, err := os.ReadFile(filepath.Join("..", "..", "..", "migrations", "0359_finance_followers_keep_banking.sql"))
	if err != nil {
		t.Fatal(err)
	}
	for _, run := range []string{"first run", "repeat"} {
		testdb.Exec(t, pool, string(sql))
		for i, p := range profiles {
			var got []string
			if err := pool.QueryRow(ctx, `SELECT specializations FROM user_profiles WHERE user_id = $1`, users[i]).Scan(&got); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(got, p.after) {
				t.Errorf("%s: profile %v became %v, want %v", run, p.before, got, p.after)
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
	if err := pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM saved_searches WHERE query_revision <> 7 OR updated_at <> $1)
		+ (SELECT count(*) FROM user_profiles WHERE updated_at <> $1)`, untouched).Scan(&edited); err != nil {
		t.Fatal(err)
	}
	if edited != 0 {
		t.Errorf("%d rows look edited by the user", edited)
	}
}
