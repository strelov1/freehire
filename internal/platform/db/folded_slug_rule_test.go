package db

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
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
	writers := map[string]bool{}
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
			for _, columns := range jobsWrites(stripSQLComments(stmt.body)) {
				if !slices.Contains(columns, "company_slug") {
					continue
				}
				writers[stmt.name] = true
				if !slices.Contains(columns, "company_slug_folded") {
					t.Errorf("%s: %s writes jobs.company_slug but not company_slug_folded — "+
						"the folded column is maintained by the write paths, not by the engine "+
						"(see migrations/0109). Add `company_slug_folded = replace(<the slug>, '-', '')`.",
						path, stmt.name)
				}
				// The slug is hashed into role_fingerprint as well, which SQL cannot compute.
				if !slices.Contains(columns, "role_fingerprint") && !refreshedByCaller[stmt.name] {
					t.Errorf("%s: %s writes jobs.company_slug but not role_fingerprint. Return the moved ids, run "+
						"jobdedup.RefreshFingerprints on them in the same transaction and add the statement to refreshedByCaller.",
						path, stmt.name)
				}
			}
		}
	}

	// Counting the population, not just the violations: a rule that silently stops
	// matching anything looks identical to a rule that passes.
	if len(writers) < 10 {
		t.Errorf("only %d statements matched as jobs.company_slug writers, expected at least 10: "+
			"the detection below has probably drifted from how the queries are written", len(writers))
	}
	for name := range refreshedByCaller {
		if !writers[name] {
			t.Errorf("refreshedByCaller names %s, which the detection below does not see as a jobs.company_slug writer", name)
		}
	}
}

// TestJobsWrites pins the detector against the shapes that defeated the ones before it: a rule that
// silently stops matching is indistinguishable from a rule that passes.
func TestJobsWrites(t *testing.T) {
	for _, tc := range []struct {
		name string
		sql  string
		want [][]string
	}{
		{"every column of the set list", "UPDATE jobs\nSET title        = $1,\n    company_slug = $2\nWHERE id = $3", [][]string{{"title", "company_slug"}}},
		{"in a CTE, after a subquery", "with moved as (\n    update jobs\n    set title = (select title, id from x), company_slug = $2\n)\nselect 1", [][]string{{"title", "company_slug"}}},
		{"after a comparison with FROM", "update jobs set reopened = title is distinct from $1, company_slug = $2", [][]string{{"reopened", "company_slug"}}},
		{"after quoted text", "update jobs set closed_reason = 'moved from (', company_slug = $1 where id = $2", [][]string{{"closed_reason", "company_slug"}}},
		{"both writes of an upsert", "insert into jobs (title, company_slug) values ($1, $2) on conflict (id) do update set title = excluded.title", [][]string{{"title", "company_slug"}, {"title"}}},
		// UpdateJobDerived reads role_fingerprint like this, which once passed for writing it.
		{"a read is not a write", "update jobs set company_slug = (select slug from x where title = $1), updated_at = case when role_fingerprint is distinct from $2 then now() end where company_slug_folded = $3 returning title", [][]string{{"company_slug", "updated_at"}}},
		{"another table", "with moved as (update jobs set title = $1) insert into companies (slug) values ($2) on conflict (slug) do update set company_slug = $2", [][]string{{"title"}}},
		{"no write at all", "select company_slug = $1 from jobs for update", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := jobsWrites(tc.sql); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("jobsWrites(%q) = %v, want %v", tc.sql, got, tc.want)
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

// jobsWrites returns the columns of each write to jobs in a statement: the list of an INSERT or the
// SET list of an UPDATE, wherever they stand.
//
// Looser detectors each missed a writer while the others kept the population guard satisfied: one
// read only the column right after SET (UpdateManualJob assigns the slug fourth), one only a SET at
// the start of a line (two renames run in a CTE), and one took a column for written wherever the
// statement named it (UpdateJobDerived also reads role_fingerprint).
func jobsWrites(sql string) [][]string {
	parts := strings.Split(strings.ToLower(sql), "'")
	for i := 1; i < len(parts); i += 2 { // quoted text
		parts[i] = ""
	}
	words := strings.Fields(strings.NewReplacer("(", " ( ", ")", " ) ", ",", " , ", "=", " = ").Replace(strings.Join(parts, "'")))
	var out [][]string
	var table string
	for i := 0; i+1 < len(words); i++ {
		switch next := words[i+1]; words[i] {
		case "into":
			if table = next; table == "jobs" {
				out = append(out, listedColumns(words[i+2:]))
			}
		case "update":
			if next != "set" { // ON CONFLICT DO UPDATE SET writes the INSERT's table
				table = next
			}
		case "set":
			if table == "jobs" {
				out = append(out, assignedColumns(words[i+1:]))
			}
		}
	}
	return out
}

// listedColumns returns what the first parentheses hold.
func listedColumns(words []string) []string {
	var columns []string
	for _, word := range words[slices.Index(words, "(")+1:] {
		if word == ")" {
			break
		}
		if word != "," {
			columns = append(columns, word)
		}
	}
	return columns
}

// assignedColumns returns the columns the SET list at the start of words assigns: its first word and
// the one after each comma that stands in no parentheses. It ends at the next clause or with the CTE.
func assignedColumns(words []string) []string {
	var columns []string
	depth := 0
	for i, word := range words {
		if depth == 0 && (word == "where" || word == "returning" || word == "from" && words[i-1] != "distinct") {
			break
		}
		if i == 0 || depth == 0 && words[i-1] == "," {
			columns = append(columns, word)
		}
		switch word {
		case "(":
			depth++
		case ")":
			depth--
		}
		if depth < 0 {
			break
		}
	}
	return columns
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
