package main

import (
	"testing"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/strelov1/freehire/internal/platform/db"
)

func TestCompanyBlocklistBlocks(t *testing.T) {
	b := newCompanyBlocklist([]db.ListIngestCompanyBlocklistRow{
		{CompanySlug: "everywhere"},
		{CompanySlug: "one-source", Source: pgtype.Text{String: "xing", Valid: true}},
	})
	store := &dbStore{blocked: b}
	for _, c := range []struct {
		slug, source string
		want         bool
	}{
		{"everywhere", "xing", true},
		{"everywhere", "adzuna", true},
		{"one-source", "xing", true},
		{"one-source", "adzuna", false},
		{"other", "xing", false},
	} {
		if got := b.blocks(c.slug, c.source); got != c.want {
			t.Errorf("blocks(%q, %q) = %v, want %v", c.slug, c.source, got, c.want)
		}
		if got := store.BlocksCompany(c.source, c.slug); got != c.want {
			t.Errorf("BlocksCompany(%q, %q) = %v, want %v", c.source, c.slug, got, c.want)
		}
	}
	if (*companyBlocklist)(nil).blocks("everywhere", "xing") {
		t.Error("nil blocklist must block nothing")
	}
}
