package pipeline

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/strelov1/freehire/internal/dict/normalize"
	"github.com/strelov1/freehire/internal/ingest/sources"
)

// fakeAliases answers CanonicalCompanies from a canned map of the registry's spellings (retired
// slugs and folded keys) to canonical slugs, and records every batch it was asked about, so a test
// can prove the lookup happens once per board rather than once per posting.
type fakeAliases struct {
	mu    sync.Mutex
	canon map[string]string
	// names is the display name per canonical slug, for the aliases a moderator made.
	names map[string]string
	calls [][]string
	err   error
}

func (f *fakeAliases) CanonicalCompanies(_ context.Context, slugs []string) (map[string]CanonicalCompany, error) {
	f.mu.Lock()
	f.calls = append(f.calls, append([]string(nil), slugs...))
	f.mu.Unlock()
	if f.err != nil {
		return nil, f.err
	}
	out := make(map[string]CanonicalCompany)
	for _, s := range slugs {
		if c, ok := normalize.MergedInto(f.canon, s); ok {
			out[s] = CanonicalCompany{Slug: c, Name: f.names[c]}
		}
	}
	return out, nil
}

// Company aliases are still resolved once per board before postings are stored.
func TestRunStoresTheCanonicalCompanySlug(t *testing.T) {
	src := fakeSource{provider: "himalayas", jobs: []sources.Job{
		{ExternalID: "1", Title: "Backend Engineer", Company: "DollarTree", URL: "u"},
		{ExternalID: "2", Title: "Data Engineer", Company: "DollarTree", URL: "u"},
	}}
	store := &fakeStore{}
	aliases := &fakeAliases{canon: map[string]string{"dollartree": "dollar-tree"}}
	r := Runner{Registry: registry(src), Store: store, Aliases: aliases}

	if _, err := r.Run(context.Background(), []sources.CompanyEntry{
		{Company: "Himalayas", Provider: "himalayas"},
	}); err != nil {
		t.Fatalf("Run: %v", err)
	}

	if len(store.saved) != 2 {
		t.Fatalf("len(saved) = %d, want 2", len(store.saved))
	}
	for _, j := range store.saved {
		if got := j.Fields().CompanySlug; got != "dollar-tree" {
			t.Errorf("stored CompanySlug = %q, want %q (the canonical slug, not the derived one)",
				got, "dollar-tree")
		}
	}
	if len(aliases.calls) != 1 {
		t.Errorf("alias lookup ran %d times, want 1 per board run", len(aliases.calls))
	}
	if got := aliases.calls[0]; len(got) != 1 || got[0] != "dollartree" {
		t.Errorf("alias lookup asked for %v, want [dollartree]", got)
	}
}

// A name the slug rule does not clean finds its company by the retired slug itself, and a name that
// only folds like that slug is another spelling, maybe of another company.
func TestRunFindsTheRetiredSlugItself(t *testing.T) {
	src := fakeSource{provider: "himalayas", jobs: []sources.Job{
		{ExternalID: "1", Title: "Backend Engineer", Company: "E2M Solutions Private", URL: "u"},
		{ExternalID: "2", Title: "Backend Engineer", Company: "E2MSolutions Private", URL: "u"},
	}}
	store := &fakeStore{}
	aliases := &fakeAliases{canon: map[string]string{"e2m-solutions-private": "e2m-solutions", "e2msolutions": "e2m-solutions"}}
	r := Runner{Registry: registry(src), Store: store, Aliases: aliases}
	if _, err := r.Run(context.Background(), []sources.CompanyEntry{{Company: "Himalayas", Provider: "himalayas"}}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	got := map[string]string{}
	for _, j := range store.saved {
		got[j.Fields().Company] = j.Fields().CompanySlug
	}
	want := map[string]string{"E2M Solutions Private": "e2m-solutions", "E2MSolutions Private": "e2msolutions-private"}
	if !maps.Equal(got, want) {
		t.Errorf("filed under %v, want %v", got, want)
	}
}

// TestRunWithoutAliasesKeepsTheDerivedSlug pins the day-one behaviour: the registry is empty
// until the merge worker writes to it, and an unwired lookup must change nothing.
func TestRunWithoutAliasesKeepsTheDerivedSlug(t *testing.T) {
	src := fakeSource{provider: "himalayas", jobs: []sources.Job{
		{ExternalID: "1", Title: "Backend Engineer", Company: "DollarTree", URL: "u"},
	}}
	store := &fakeStore{}
	r := Runner{Registry: registry(src), Store: store}

	if _, err := r.Run(context.Background(), []sources.CompanyEntry{
		{Company: "Himalayas", Provider: "himalayas"},
	}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if got := store.saved[0].Fields().CompanySlug; got != "dollartree" {
		t.Errorf("CompanySlug = %q, want %q", got, "dollartree")
	}
}

// A moderator alias gives the posting the canon's display name and a public_slug derived from
// it; a rule-made alias (no name from the lookup) keeps the source's spelling. A CompanyKey
// posting resolves the same way. A canon's name that derives to another slug is not stored,
// since cmd/backfill-derive would re-derive that slug from it: the posting keeps the source's
// spelling and stays on the canon, also when the alias key folds to the canon's own slug.
func TestRunAppliesTheModeratorAliasDisplayName(t *testing.T) {
	src := fakeSource{provider: "himalayas", jobs: []sources.Job{
		{ExternalID: "1", Title: "Backend Engineer", Company: "Acme Wrong", URL: "u"},
		{ExternalID: "2", Title: "Backend Engineer", Company: "DollarTree", URL: "u"},
		{ExternalID: "3", Title: "Backend Engineer", Company: "Shared Label", CompanyKey: "Acme Wrong", URL: "u"},
		{ExternalID: "4", Title: "Backend Engineer", Company: "Globex Works", URL: "u"},
		{ExternalID: "5", Title: "Backend Engineer", Company: "Initech Corp", URL: "u"},
		{ExternalID: "6", Title: "Backend Engineer", Company: "Umbrella Wrong", URL: "u"},
	}}
	store := &fakeStore{}
	aliases := &fakeAliases{
		canon: map[string]string{
			"acmewrong": "acme", "dollartree": "dollar-tree", "globexworks": "globex-works",
			"initech": "initech", "umbrellawrong": "umbrella",
		},
		names: map[string]string{
			"acme": "Acme", "globex-works": "Globex International",
			"initech": "Initech", "umbrella": "Umbrella Pharma",
		},
	}
	r := Runner{Registry: registry(src), Store: store, Aliases: aliases}
	if _, err := r.Run(context.Background(), []sources.CompanyEntry{
		{Company: "Himalayas", Provider: "himalayas"},
	}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(store.saved) != 6 {
		t.Fatalf("len(saved) = %d, want 6", len(store.saved))
	}
	// The slug, not its fold: the registry also answers for a retired slug itself.
	if asked := aliases.calls[0]; !slices.Contains(asked, "acme-wrong") {
		t.Errorf("alias lookup asked for %v, want acme-wrong among them", asked)
	}
	// {company, slug, public_slug must contain, public_slug must not contain}
	want := map[string][4]string{
		"1": {"Acme", "acme", "acme", "wrong"},
		"2": {"DollarTree", "dollar-tree", "dollartree", "-"},
		"3": {"Acme", "acme", "acme", "wrong"},
		"4": {"Globex Works", "globex-works", "globex-works", "international"},
		"5": {"Initech", "initech", "initech", "-"},
		"6": {"Umbrella Wrong", "umbrella", "umbrella-wrong", "pharma"},
	}
	for _, j := range store.saved {
		f := j.Fields()
		w, ok := want[f.ExternalID[strings.LastIndex(f.ExternalID, ":")+1:]]
		if !ok {
			t.Fatalf("unexpected external id %q", f.ExternalID)
		}
		if w[3] != "-" && strings.Contains(f.PublicSlug, w[3]) {
			t.Errorf("%s: public_slug %q contains %q, so it was built from the wrong name", f.ExternalID, f.PublicSlug, w[3])
		}
		if f.Company != w[0] || f.CompanySlug != w[1] || !strings.Contains(f.PublicSlug, w[2]) {
			t.Errorf("%s: company=%q slug=%q public_slug=%q, want company %q slug %q public_slug containing %q",
				f.ExternalID, f.Company, f.CompanySlug, f.PublicSlug, w[0], w[1], w[2])
		}
	}
	if len(aliases.calls) != 1 {
		t.Errorf("alias lookup ran %d times, want 1 per board run", len(aliases.calls))
	}
}

// A streaming board resolves its companies batch by batch, and a moderator alias gives those
// postings the canon's name the same way.
func TestRunStreamingBoardAppliesTheModeratorAliasDisplayName(t *testing.T) {
	src := fakeStreamingSource{provider: "jobtech", failAfter: -1, jobs: []sources.Job{
		{ExternalID: "1", Title: "Backend Engineer", Company: "Acme Wrong", URL: "u"},
		{ExternalID: "2", Title: "Backend Engineer", Company: "DollarTree", URL: "u"},
	}}
	store := &fakeStore{}
	aliases := &fakeAliases{
		canon: map[string]string{"acmewrong": "acme", "dollartree": "dollar-tree"},
		names: map[string]string{"acme": "Acme"},
	}
	r := Runner{Registry: registry(src), Store: store, Aliases: aliases}
	if _, err := r.Run(context.Background(), []sources.CompanyEntry{
		{Company: "Jobtech", Provider: "jobtech"},
	}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(store.saved) != 2 {
		t.Fatalf("len(saved) = %d, want 2", len(store.saved))
	}
	want := map[string][2]string{"1": {"Acme", "acme"}, "2": {"DollarTree", "dollar-tree"}}
	for _, j := range store.saved {
		f := j.Fields()
		w := want[f.ExternalID[strings.LastIndex(f.ExternalID, ":")+1:]]
		if f.Company != w[0] || f.CompanySlug != w[1] {
			t.Errorf("%s: company=%q slug=%q, want company %q slug %q",
				f.ExternalID, f.Company, f.CompanySlug, w[0], w[1])
		}
	}
}

// A failed lookup keeps the source's spelling and the derived slug, and the board continues.
func TestRunKeepsTheSourceSpellingWhenTheAliasLookupFails(t *testing.T) {
	src := fakeSource{provider: "himalayas", jobs: []sources.Job{
		{ExternalID: "1", Title: "Backend Engineer", Company: "Acme Wrong", URL: "u"},
	}}
	store := &fakeStore{}
	r := Runner{Registry: registry(src), Store: store, Aliases: &fakeAliases{err: errors.New("down")}}
	if _, err := r.Run(context.Background(), []sources.CompanyEntry{
		{Company: "Himalayas", Provider: "himalayas"},
	}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(store.saved) != 1 {
		t.Fatalf("len(saved) = %d, want 1", len(store.saved))
	}
	if f := store.saved[0].Fields(); f.Company != "Acme Wrong" || f.CompanySlug != "acme-wrong" {
		t.Errorf("company=%q slug=%q, want the source's spelling and derived slug", f.Company, f.CompanySlug)
	}
}
