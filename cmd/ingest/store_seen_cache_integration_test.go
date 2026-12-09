//go:build integration

package main

import (
	"context"
	"testing"

	"github.com/strelov1/freehire/internal/job/job"
	"github.com/strelov1/freehire/internal/job/jobderive"
	"github.com/strelov1/freehire/internal/platform/testdb"
)

// One store reads a boardless provider's seen-set once and serves later boards from memory,
// with the postings it has since saved or read folded in, so a posting one board hydrated is
// not bought again on the next.
func TestExistingExternalIDs_ProviderWideSetIsReadOncePerRun(t *testing.T) {
	pool := testdb.Pool(t)
	ctx := context.Background()
	store := newDBStore(pool, 1, newCrawledSet(), nil, defaultSeenPolicy())
	if err := store.Save(ctx, cheapPosting("9001", "Go Engineer")); err != nil {
		t.Fatal(err)
	}
	first, err := store.ExistingExternalIDs(ctx, "lever", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(first) != 1 {
		t.Fatalf("first lookup = %v, want the one stored posting", first)
	}

	// A row that appears behind the store's back is not re-read: the set is cached.
	if err := newDBStore(pool, 1, newCrawledSet(), nil, defaultSeenPolicy()).Save(ctx, cheapPosting("9002", "Go Engineer II")); err != nil {
		t.Fatal(err)
	}
	// A row this store saves is folded in without a read.
	if err := store.Save(ctx, cheapPosting("9003", "Go Engineer III")); err != nil {
		t.Fatal(err)
	}
	// A reused catalogue body was not read: it must stay out, so a stale body is retried.
	if err := store.Save(ctx, catalogueBodyPosting("9004", "Go Engineer IV")); err != nil {
		t.Fatal(err)
	}
	// A LinkedIn read joins LinkedIn's cached set, and never another provider's.
	if _, err := store.ExistingExternalIDs(ctx, "linkedin", ""); err != nil {
		t.Fatal(err)
	}
	if err := store.RecordLinkedInRead(ctx, "555", "external"); err != nil {
		t.Fatal(err)
	}
	linkedin, err := store.ExistingExternalIDs(ctx, "linkedin", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := linkedin["555"]; !ok {
		t.Error("a linkedin read recorded after the load is missing from linkedin's cached set")
	}

	fresh, err := newDBStore(pool, 1, newCrawledSet(), nil, defaultSeenPolicy()).ExistingExternalIDs(ctx, "lever", "")
	if err != nil {
		t.Fatal(err)
	}
	cached, err := store.ExistingExternalIDs(ctx, "lever", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(fresh) != 4 || len(cached) != 2 {
		t.Fatalf("fresh = %v (want 4), cached = %v (want the first load plus this store's save)", fresh, cached)
	}
	for id := range cached {
		if _, ok := fresh[id]; !ok {
			t.Errorf("cached id %q is not a stored external_id", id)
		}
	}
	if _, ok := cached["555"]; ok {
		t.Error("a linkedin read leaked into lever's set")
	}
}

// catalogueBodyPosting is cheapPosting with its body marked as reused from the stored row.
func catalogueBodyPosting(externalID, title string) job.Job {
	j, err := job.New(job.Draft{
		Input: jobderive.Input{
			Source:      "lever",
			ExternalID:  externalID,
			Title:       title,
			Company:     "Acme",
			Location:    "Berlin, Germany",
			Description: "<p>We are looking for a backend engineer to build services.</p>",
		},
		URL:               "https://jobs.lever.co/acme/" + externalID,
		BodyFromCatalogue: true,
	})
	if err != nil {
		panic(err)
	}
	return j
}
