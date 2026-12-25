//go:build integration

package db

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/strelov1/freehire/internal/platform/testdb"
)

// Migration 0329 moves startup.jobs postings filed as "bei <Name>" onto the employer's own slug.
// The template database already ran it over nothing, so the test seeds the old shape and runs
// the file again, as the deploy does over the real rows.
func TestStartupJobsBeiMigration_MovesPostingsAndReconcilesCompanies(t *testing.T) {
	pool := testdb.Pool(t)
	ctx := context.Background()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	job := func(source, externalID, company, slug string) int64 {
		t.Helper()
		var id int64
		err := pool.QueryRow(ctx, `
			INSERT INTO jobs (source, external_id, url, title, company, company_slug, company_slug_folded, public_slug)
			VALUES ($1, $2, 'https://example.test/job', 'Physicist', $3, $4, replace($4, '-', ''), $1 || '-' || $2)
			RETURNING id`, source, externalID, company, slug).Scan(&id)
		if err != nil {
			t.Fatalf("insert job %s:%s: %v", source, externalID, err)
		}
		return id
	}

	// Menlo: only the bei-* company row exists, the destination has none.
	exec(`INSERT INTO companies (slug, name) VALUES ('bei-menlo-systems', 'bei Menlo Systems GmbH')`)
	menlo := job("startupjobs", "1", "bei Menlo Systems GmbH", "bei-menlo-systems")
	// Globex: its fold is already merged into a canonical slug, which ingest resolves to.
	exec(`INSERT INTO companies (slug, name) VALUES ('globex-corp', 'Globex Corp'), ('bei-globex', 'bei Globex')`)
	exec(`INSERT INTO company_slug_aliases (alias_slug, canonical_slug, folded_key, reason)
	      VALUES ('globex', 'globex-corp', 'globex', 'spelling')`)
	globex := job("startupjobs", "2", "bei Globex", "bei-globex")
	// Another source's bei-* posting is not this migration's to move, nor is its company.
	exec(`INSERT INTO companies (slug, name) VALUES ('bei-adi', 'bei ADI')`)
	xing := job("xing", "3", "bei ADI", "bei-adi")

	sql, err := os.ReadFile(filepath.Join("..", "..", "..", "migrations", "0329_startupjobs_drop_bei_company_prefix.sql"))
	if err != nil {
		t.Fatal(err)
	}
	exec(string(sql))

	for _, want := range []struct {
		id                    int64
		company, slug, folded string
	}{
		{menlo, "Menlo Systems GmbH", "menlo-systems", "menlosystems"},
		{globex, "Globex", "globex-corp", "globexcorp"},
		{xing, "bei ADI", "bei-adi", "beiadi"},
	} {
		var company, slug, folded string
		if err := pool.QueryRow(ctx, `SELECT company, company_slug, company_slug_folded FROM jobs WHERE id = $1`, want.id).
			Scan(&company, &slug, &folded); err != nil {
			t.Fatal(err)
		}
		if company != want.company || slug != want.slug || folded != want.folded {
			t.Errorf("job %d = %q %q %q, want %q %q %q", want.id, company, slug, folded, want.company, want.slug, want.folded)
		}
	}

	companies := map[string]bool{}
	rows, err := pool.Query(ctx, `SELECT slug FROM companies`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		companies[s] = true
	}
	rows.Close()
	for slug, want := range map[string]bool{
		"menlo-systems": true, "bei-menlo-systems": false,
		"globex-corp": true, "bei-globex": false,
		"bei-adi": true,
	} {
		if companies[slug] != want {
			t.Errorf("companies row %q exists = %v, want %v", slug, companies[slug], want)
		}
	}

	for alias, want := range map[string]string{"bei-menlo-systems": "menlo-systems", "bei-globex": "globex-corp"} {
		var canonical string
		if err := pool.QueryRow(ctx, `SELECT canonical_slug FROM company_slug_aliases WHERE alias_slug = $1`, alias).Scan(&canonical); err != nil || canonical != want {
			t.Errorf("alias %q -> %q (%v), want %q", alias, canonical, err, want)
		}
	}

	var queued int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM search_outbox WHERE job_id = ANY($1)`, []int64{menlo, globex, xing}).Scan(&queued); err != nil {
		t.Fatal(err)
	}
	if queued != 2 {
		t.Errorf("search_outbox holds %d of the jobs, want the 2 moved ones", queued)
	}
}
