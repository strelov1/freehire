package job_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/strelov1/freehire/internal/dict/normalize"
	"github.com/strelov1/freehire/internal/job/job"
	"github.com/strelov1/freehire/internal/job/jobderive"
	"github.com/strelov1/freehire/internal/platform/db"
)

// registry answers like company_slug_aliases: for a slug as it is, then for its fold.
type registry map[string]db.ResolveCompanySlugAliasesRow

func (r registry) ResolveCompanySlugAliases(_ context.Context, slugs []string) ([]db.ResolveCompanySlugAliasesRow, error) {
	var rows []db.ResolveCompanySlugAliasesRow
	for _, slug := range slugs {
		row, ok := r[slug]
		if !ok {
			row, ok = r[normalize.FoldSlug(slug)]
		}
		if ok {
			row.Slug = slug
			rows = append(rows, row)
		}
	}
	return rows, nil
}

type brokenRegistry struct{}

func (brokenRegistry) ResolveCompanySlugAliases(context.Context, []string) ([]db.ResolveCompanySlugAliasesRow, error) {
	return nil, errors.New("connection lost")
}

func fieldsOf(t *testing.T, company string) job.Fields {
	t.Helper()
	j, err := job.New(job.Draft{Input: jobderive.Input{
		Source: "telegram", ExternalID: "devjobs/1/0", Title: "Backend Engineer", Company: company,
	}})
	if err != nil {
		t.Fatal(err)
	}
	return j.Fields()
}

func TestResolveCompany(t *testing.T) {
	merged := registry{
		"freedom24": {CanonicalSlug: "freedom-24"},
		// A retired slug whose name the rule does not clean: only the slug itself finds it.
		"e2m-solutions-private": {CanonicalSlug: "e2m-solutions"},
		// A moderator decided that this source names the wrong employer.
		"acmejobs": {CanonicalSlug: "acme", DisplayName: "Acme"},
		// The canon's name derives to another slug, so it must not be written to the posting.
		"globexhr": {CanonicalSlug: "globex", DisplayName: "Globex Holding"},
	}
	for company, want := range map[string]struct{ slug, name string }{
		"Freedom24":             {"freedom-24", "Freedom24"},
		"FREEDOM 24 Ltd":        {"freedom-24", "FREEDOM 24 Ltd"},
		"E2M Solutions Private": {"e2m-solutions", "E2M Solutions Private"},
		"Acme Jobs":             {"acme", "Acme"},
		"Globex HR":             {"globex", "Globex HR"},
		"Initech":               {"initech", "Initech"},
		"":                      {"", ""},
	} {
		f := fieldsOf(t, company)
		if err := f.ResolveCompany(t.Context(), merged); err != nil {
			t.Fatal(err)
		}
		if f.CompanySlug != want.slug || f.Company != want.name {
			t.Errorf("%q: filed under %q as %q, want %q as %q", company, f.CompanySlug, f.Company, want.slug, want.name)
		}
	}
}

// The posting must be the same row a crawl of the canon would write: same address, same role identity.
func TestResolveCompanyMatchesTheCanonsOwnPosting(t *testing.T) {
	f, own := fieldsOf(t, "Acme Jobs"), fieldsOf(t, "Acme")
	if err := f.ResolveCompany(t.Context(), registry{"acmejobs": {CanonicalSlug: "acme", DisplayName: "Acme"}}); err != nil {
		t.Fatal(err)
	}
	got, want := f.UpsertParams(), own.UpsertParams()
	if got.PublicSlug != want.PublicSlug || got.RoleFingerprint != want.RoleFingerprint || got.ContentHash != want.ContentHash {
		t.Errorf("params = %v, want %v", []any{got.PublicSlug, got.RoleFingerprint, got.ContentHash},
			[]any{want.PublicSlug, want.RoleFingerprint, want.ContentHash})
	}
}

// An unread registry is not an empty one: the write has to fail and be tried again.
func TestResolveCompanyReportsAFailedRead(t *testing.T) {
	f := fieldsOf(t, "Freedom24")
	before := []string{f.CompanySlug, f.Company}
	if err := f.ResolveCompany(t.Context(), brokenRegistry{}); err == nil {
		t.Error("a failed read reported no error")
	}
	if got := []string{f.CompanySlug, f.Company}; !slices.Equal(got, before) {
		t.Errorf("fields changed to %v on a failed read", got)
	}
}
