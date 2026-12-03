package main

import (
	"context"
	"strings"
	"testing"

	"github.com/strelov1/freehire/internal/ingest/boardcatalog"
	"github.com/strelov1/freehire/internal/ingest/sources"
)

const file = `
groups:
  it: &it [software engineer, " Data Engineer "]
searches:
  - providers: [linkedin, indeed]
    keywords: [*it, rust developer]
    regions: [Germany, Remote]
    tenants: {pages: 3}
  - providers: [linkedin]
    keywords: [software engineer]
    regions: [Germany]
    tenants: {pages: 9}
`

func TestParseSpecExpandsBlocksAndAnchors(t *testing.T) {
	d, err := parseSpec([]byte(file), sources.Taxonomy())
	if err != nil {
		t.Fatal(err)
	}
	if got := len(d.Boards); got != 12 { // 2 providers × 3 keywords × 2 regions; the repeat is dropped
		t.Fatalf("boards = %d, want 12", got)
	}
	if !d.Managed["linkedin"] || !d.Managed["indeed"] || len(d.Managed) != 2 {
		t.Fatalf("managed = %v", d.Managed)
	}
	first := d.Boards[0]
	if first.Board != "software engineer" || first.Region != "Germany" || first.Tenants["pages"] != "3" {
		t.Fatalf("first board = %+v (the repeat must keep the first block's tenants)", first)
	}
	if d.Boards[2].Board != "Data Engineer" {
		t.Fatalf("keyword not trimmed: %q", d.Boards[2].Board)
	}
}

func TestParseSpecRefuses(t *testing.T) {
	for name, raw := range map[string]string{
		"empty":               "searches: []",
		"unknown provider":    "searches: [{providers: [nope], keywords: [x]}]",
		"unknown field":       "searches: [{providers: [linkedin], keyword: [x], regions: [Germany]}]",
		"no keywords":         "searches: [{providers: [linkedin], regions: [Germany]}]",
		"linkedin, no region": "searches: [{providers: [linkedin], keywords: [x]}]",
	} {
		if _, err := parseSpec([]byte(raw), sources.Taxonomy()); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
}

type fakeRepo struct {
	live    map[string][]boardcatalog.Board
	retired []string
	added   []string
}

func (f *fakeRepo) ListActiveForProvider(_ context.Context, p string) ([]boardcatalog.Board, error) {
	return f.live[p], nil
}

func (f *fakeRepo) Retire(_ context.Context, p, b, r string) (boardcatalog.Retirement, error) {
	f.retired = append(f.retired, p+"/"+b+"/"+r)
	return boardcatalog.Retirement{Retired: true}, nil
}

func (f *fakeRepo) Insert(_ context.Context, in boardcatalog.InsertInput, _ boardcatalog.Status) (boardcatalog.Board, error) {
	f.added = append(f.added, in.Provider+"/"+in.Board+"/"+in.Region)
	return boardcatalog.Board{Status: boardcatalog.StatusPending}, nil
}

func TestSyncAddsMissingAndRetiresOnlyCuratorBoards(t *testing.T) {
	d, err := parseSpec([]byte("searches: [{providers: [linkedin], keywords: [golang, rust], regions: [Germany]}]"), sources.Taxonomy())
	if err != nil {
		t.Fatal(err)
	}
	user := int64(7)
	repo := &fakeRepo{live: map[string][]boardcatalog.Board{
		"linkedin": {
			{Provider: "linkedin", Board: "GoLang", Region: "Germany", Surface: "curator"},                  // kept: case-insensitive match
			{Provider: "linkedin", Board: "nurse", Region: "Germany", Surface: "curator"},                   // retired
			{Provider: "linkedin", Board: "golang", Region: "France", Surface: "curator"},                   // retired: other region
			{Provider: "linkedin", Board: "teacher", Region: "Germany", Surface: "web", SubmittedBy: &user}, // a user's: kept
		},
		"indeed": {{Provider: "indeed", Board: "nurse", Surface: "curator"}}, // unmanaged: kept
	}}

	if err := syncSearches(context.Background(), repo, repo, d, false, 25); err != nil {
		t.Fatal(err)
	}
	if len(repo.added)+len(repo.retired) != 0 {
		t.Fatalf("dry run wrote: added=%v retired=%v", repo.added, repo.retired)
	}

	if err := syncSearches(context.Background(), repo, repo, d, true, 25); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(repo.added, ","); got != "linkedin/rust/Germany" {
		t.Fatalf("added = %s", got)
	}
	if got := strings.Join(repo.retired, ","); got != "linkedin/nurse/Germany,linkedin/golang/France" {
		t.Fatalf("retired = %s", got)
	}
}

func TestSyncRefusesMassRetirement(t *testing.T) {
	d, _ := parseSpec([]byte("searches: [{providers: [linkedin], keywords: [golang], regions: [Germany]}]"), sources.Taxonomy())
	repo := &fakeRepo{live: map[string][]boardcatalog.Board{"linkedin": {
		{Provider: "linkedin", Board: "a", Region: "Germany", Surface: "curator"},
		{Provider: "linkedin", Board: "b", Region: "Germany", Surface: "curator"},
	}}}
	if err := syncSearches(context.Background(), repo, repo, d, true, 1); err == nil {
		t.Fatal("want a refusal over --max-retire")
	}
	if len(repo.added)+len(repo.retired) != 0 {
		t.Fatalf("refused run wrote: added=%v retired=%v", repo.added, repo.retired)
	}
}

// TestCommittedSpecParses keeps the repository's search-keywords.yml loadable: production syncs
// it from main, so a broken edit must fail CI, not the hourly sync.
func TestCommittedSpecParses(t *testing.T) {
	want, err := loadSpec("../../search-keywords.yml")
	if err != nil {
		t.Fatal(err)
	}
	if len(want.Boards) == 0 {
		t.Fatal("search-keywords.yml expands to no searches")
	}
}
