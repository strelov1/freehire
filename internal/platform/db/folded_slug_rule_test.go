package db

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// refreshedByCaller names the statements that move stored postings to another company page and
// return their ids, on which the caller runs jobdedup.RefreshFingerprints in the same transaction.
var refreshedByCaller = map[string]bool{
	"RenameSlugCompany":              true,
	"RenamePlaceholderBoardJobs":     true,
	"RekeyCompanySlugChunk":          true,
	"RekeyAndRenameCompanySlugChunk": true,
}

// TestEveryCompanySlugWriteAlsoWritesTheFoldedColumn pins a rule that only a comment
// would otherwise hold.
//
// jobs.company_slug_folded duplicates `replace(company_slug, '-', ”)` as a stored
// column, because the planner cannot estimate a predicate on an expression when the
// values arrive as a parameter (migrations/0109 carries the measurements: 271s per
// batch against 491ms for the same shape over a plain column). It is NOT a generated
// column — adding one would rewrite a 7.4M-row, 95 GB table under ACCESS EXCLUSIVE —
// so the engine does not maintain it. The write paths do.
//
// That means a new statement writing company_slug and forgetting the folded column is
// silently wrong in the worst way available: nothing errors, the row simply stops
// matching the suppression pass, and the aggregator duplicate it should have hidden
// stays in the index. This test is cheaper than discovering that from a bug report.
func TestEveryCompanySlugWriteAlsoWritesTheFoldedColumn(t *testing.T) {
	const queryDir = "queries"

	entries, err := os.ReadDir(queryDir)
	if err != nil {
		t.Fatalf("read %s: %v", queryDir, err)
	}

	// Only jobs carries the folded column; a write to some other table's company_slug
	// (company_votes, company_feedback, application_events …) is not in scope.
	var checked int
	seen := map[string]bool{}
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
			// Judge the SQL, not the prose around it. A statement whose comment merely
			// MENTIONS the folded column ("company_slug_folded is written below", or a
			// TODO to write it) satisfied this check while leaving the column unwritten —
			// which is precisely the silent failure the rule exists to prevent. Block
			// comments count as prose too.
			body := stripSQLComments(stmt.body)
			if !writesJobsCompanySlug(body) {
				continue
			}
			checked++
			seen[stmt.name] = true
			if !strings.Contains(body, "company_slug_folded") {
				t.Errorf("%s: %s writes jobs.company_slug but not company_slug_folded — "+
					"the folded column is maintained by the write paths, not by the engine "+
					"(see migrations/0109). Add `company_slug_folded = replace(<the slug>, '-', '')`.",
					path, stmt.name)
			}
			// The slug is hashed into role_fingerprint as well, which SQL cannot compute.
			if !strings.Contains(body, "role_fingerprint") && !refreshedByCaller[stmt.name] {
				t.Errorf("%s: %s writes jobs.company_slug but not role_fingerprint. Return the moved ids, run "+
					"jobdedup.RefreshFingerprints on them in the same transaction and add the statement to refreshedByCaller.",
					path, stmt.name)
			}
		}
	}

	// Counting the population, not just the violations: a rule that silently stops
	// matching anything looks identical to a rule that passes.
	if checked < 6 {
		t.Errorf("only %d statements matched as jobs.company_slug writers, expected at least 6 "+
			"(UpsertJob, UpsertManualJob, UpdateManualJob, InsertPrivateJob, RenameSlugCompany, "+
			"RekeyCompanySlugChunk) — the detection below has probably drifted from how the "+
			"queries are written", checked)
	}
	for name := range refreshedByCaller {
		if !seen[name] {
			t.Errorf("refreshedByCaller names %s, which the detection below does not see as a jobs.company_slug writer", name)
		}
	}
}

// TestAssignsCompanySlugInSetClause pins the detector against the shape that defeated it.
//
// A rule that silently stops matching is indistinguishable from a rule that passes, and this
// one did exactly that: it read only the column immediately after SET, so UpdateManualJob and
// UpdateJobDerived — which assign company_slug fourth and mid-list — were never checked, and
// both rewrote the slug while leaving the folded column stale. The population guard did not
// notice, because five other statements still matched.
func TestAssignsCompanySlugInSetClause(t *testing.T) {
	for _, tc := range []struct {
		name string
		sql  string
		want bool
	}{
		{"first in the set list", "update jobs\nset company_slug = $1\nwhere id = $2", true},
		{"not first in the set list", "update jobs\nset title = $1,\n    company_slug = $2\nwhere id = $3", true},
		{"in a CTE, after a subquery", "with moved as (\n    update jobs\n    set title = (select title from x), company_slug = $2\n    where id = $3\n)\nselect 1", true},
		{"after a comparison with FROM", "update jobs set reopened = title is distinct from $1, company_slug = $2", true},
		{"after quoted text", "update jobs\nset closed_reason = 'moved from (', company_slug = $1\nwhere id = $2", true},
		{"read in a subquery is not a write", "update jobs\nset title = (select title from x where company_slug = $1)\nwhere id = $2", false},
		{"read after the CTE is not a write", "with moved as (update jobs set title = $1) select 1 from x where company_slug = $2", false},
		{"aligned with padding", "update jobs\nset title        = $1,\n    company_slug     = $2\nwhere id = $3", true},
		{"only the folded column is assigned", "update jobs\nset company_slug_folded = $1\nwhere id = $2", false},
		{"read in the where clause is not a write", "update jobs\nset title = $1\nwhere company_slug = $2", false},
		{"read in a returning clause is not a write", "update jobs\nset title = $1\nreturning company_slug = $2", false},
		{"no set clause at all", "select company_slug = $1 from jobs", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := assignsCompanySlugInSetClause(tc.sql); got != tc.want {
				t.Errorf("assignsCompanySlugInSetClause(%q) = %v, want %v", tc.sql, got, tc.want)
			}
		})
	}
}

// A mention of the folded column inside a comment must not count as writing it, whichever
// comment syntax carries the mention — and stripping one syntax must never eat real SQL.
func TestStripSQLComments(t *testing.T) {
	for _, tc := range []struct {
		name string
		sql  string
		want string
	}{
		{"line comment", "set company_slug = $1 -- company_slug_folded later", "set company_slug = $1 "},
		{"block comment", "set company_slug = $1 /* company_slug_folded later */, title = $2", "set company_slug = $1  , title = $2"},
		{"block comment across lines", "set company_slug = $1 /* TODO\ncompany_slug_folded */\nwhere id = $2", "set company_slug = $1  \nwhere id = $2"},
		{"two block comments", "a /* x */ b /* y */ c", "a   b   c"},
		{"a comment between tokens keeps them apart", "update jobs/* note */set company_slug = $1", "update jobs set company_slug = $1"},
		{"a line comment holding /* does not start a block", "-- see /api/v1/insights/*\nset title = $1 */ x", "\nset title = $1 */ x"},
		{"an unterminated block is left alone", "set title = $1 /* company_slug_folded", "set title = $1 /* company_slug_folded"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := stripSQLComments(tc.sql); got != tc.want {
				t.Errorf("stripSQLComments(%q) = %q, want %q", tc.sql, got, tc.want)
			}
		})
	}
}

type namedQuery struct {
	name string
	body string
}

// splitNamedQueries cuts a sqlc query file into its `-- name: X` statements.
func splitNamedQueries(src string) []namedQuery {
	var out []namedQuery
	var cur *namedQuery
	for _, line := range strings.Split(src, "\n") {
		if after, ok := strings.CutPrefix(strings.TrimSpace(line), "-- name:"); ok {
			if cur != nil {
				out = append(out, *cur)
			}
			cur = &namedQuery{name: strings.Fields(after)[0]}
			continue
		}
		if cur != nil {
			cur.body += line + "\n"
		}
	}
	if cur != nil {
		out = append(out, *cur)
	}
	return out
}

// writesJobsCompanySlug reports whether a statement inserts into or updates
// jobs.company_slug. Deliberately loose on the write side and strict about the table:
// a false positive costs one obvious column to add, a false negative costs a silently
// unsuppressed duplicate.
func writesJobsCompanySlug(body string) bool {
	lower := strings.ToLower(body)
	touchesJobs := strings.Contains(lower, "insert into jobs") || strings.Contains(lower, "update jobs")
	if !touchesJobs {
		return false
	}
	// An INSERT names the column in its list; an UPDATE assigns to it. Reading it in a
	// WHERE/ON/RETURNING clause is not a write, so those forms must not match.
	return strings.Contains(lower, "company, company_slug,") || assignsCompanySlugInSetClause(lower)
}

// assignsCompanySlugInSetClause reports whether an UPDATE assigns company_slug ANYWHERE in a SET
// list, wherever the list stands.
//
// Reading only the column right after SET missed UpdateManualJob, which assigns it fourth, and
// reading only a SET that starts a line missed the two renames that run in a CTE. Five other
// statements still matched each time, so the population guard stayed satisfied and the whole thing
// looked healthy.
//
// The list ends at the next clause, because `WHERE company_slug = $1` is a READ, as is one in a
// subquery: matching it would demand the folded column from statements that write nothing.
func assignsCompanySlugInSetClause(lower string) bool {
	parts := strings.Split(lower, "'")
	for i := 1; i < len(parts); i += 2 { // quoted text
		parts[i] = ""
	}
	words := strings.Fields(strings.NewReplacer("(", " ( ", ")", " ) ", ",", " , ", "=", " = ").Replace(strings.Join(parts, "'")))
	inSet, depth := false, 0
	for i, word := range words {
		switch word {
		case "set":
			inSet, depth = true, 0
		case "(":
			depth++
		case ")":
			depth--
			inSet = inSet && depth >= 0
		case "where", "from", "returning":
			inSet = inSet && (depth > 0 || words[i-1] == "distinct")
		case "company_slug":
			if inSet && depth == 0 && i+1 < len(words) && words[i+1] == "=" {
				return true
			}
		}
	}
	return false
}

// stripSQLComments drops `-- …` line comments and `/* … */` block comments from a statement so
// the rule reads the SQL and not the commentary. Line comments go first: a line comment may
// itself contain `/*` (an endpoint path like `/api/v1/insights/*`), and reading that as the
// start of a block comment would cut real SQL up to the next `*/`. A `--` or `/*` inside a
// string literal would be cut too; no query here holds one, and the failure direction is
// safe — a statement would look like it writes LESS than it does, which errs toward reporting
// a violation rather than hiding one.
func stripSQLComments(body string) string {
	lines := strings.Split(body, "\n")
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		if i := strings.Index(line, "--"); i >= 0 {
			line = line[:i]
		}
		out = append(out, line)
	}
	return stripBlockComments(strings.Join(out, "\n"))
}

// stripBlockComments replaces every `/* … */` in body with a space — the separator Postgres
// itself reads it as, so `jobs/* note */SET` stays two tokens instead of becoming `jobsSET`
// and hiding the SET clause. An unterminated `/*` is left as it is: Postgres rejects one, so
// sqlc would never have compiled the statement in the first place.
func stripBlockComments(body string) string {
	for {
		start := strings.Index(body, "/*")
		if start < 0 {
			return body
		}
		end := strings.Index(body[start+2:], "*/")
		if end < 0 {
			return body
		}
		body = body[:start] + " " + body[start+2+end+2:]
	}
}
