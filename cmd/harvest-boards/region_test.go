package main

import (
	"context"
	"testing"

	"github.com/strelov1/freehire/internal/ingest/boardcatalog"
	"github.com/strelov1/freehire/internal/ingest/sources"
)

func TestProberInRegion(t *testing.T) {
	lever, _ := proberFor("lever")
	mokahr, _ := proberFor("mokahr")
	greenhouse, _ := proberFor("greenhouse")
	taleo, _ := proberFor("taleo") // adapter-probed, and its adapter ignores the entry's region
	if got, err := proberInRegion("lever", lever, ""); err != nil || got != lever {
		t.Fatalf("default region = %v, %v; want the prober itself", got, err)
	}
	if got, err := proberInRegion("lever", lever, "eu"); err != nil || got != (leverProber{region: "eu"}) {
		t.Fatalf("lever eu = %v, %v", got, err)
	}
	if got, err := proberInRegion("mokahr", mokahr, "r1"); err != nil || got.(adapterProber).region != "r1" {
		t.Fatalf("mokahr r1 = %v, %v", got, err)
	}
	for _, tc := range []struct {
		provider, region string
		p                prober
	}{{"lever", "us", lever}, {"greenhouse", "eu", greenhouse}, {"taleo", "eu", taleo}, {"mokahr", "eu", mokahr}} {
		if _, err := proberInRegion(tc.provider, tc.p, tc.region); err == nil {
			t.Errorf("%s %s: want an error", tc.provider, tc.region)
		}
	}
}

// An EU board lives on Lever's EU hosts: probed there, it is live; the default API knows a
// different set of boards.
func TestLeverEUProbesTheEUHosts(t *testing.T) {
	g := fakeGetter{
		"https://api.eu.lever.co/v0/postings/acme?mode=json": `[{"id":"a"},{"id":"b"}]`,
		"https://api.lever.co/v0/postings/acme?mode=json":    `[]`,
	}
	eu := leverProber{region: "eu"}
	if _, n, err := eu.probe(context.Background(), g, "acme"); err != nil || n != 2 {
		t.Fatalf("eu probe = %d, %v; want 2 postings", n, err)
	}
	if ids, err := eu.postingIDs(context.Background(), g, "acme"); err != nil || len(ids) != 2 {
		t.Fatalf("eu postingIDs = %v, %v", ids, err)
	}
	if _, n, _ := (leverProber{}).probe(context.Background(), g, "acme"); n != 0 {
		t.Fatalf("default probe = %d, want the default API's empty board", n)
	}
}

func TestBoardsInRegionKeepsOneRegion(t *testing.T) {
	listed := []sources.CompanyEntry{{Board: "acme"}, {Board: "beta", Region: "eu"}, {Board: "acme", Region: "eu"}}
	if got := boardsInRegion(listed, "eu"); len(got) != 2 || !got["acme"] || !got["beta"] {
		t.Fatalf("eu = %v", got)
	}
	if got := boardsInRegion(listed, ""); len(got) != 1 || !got["acme"] {
		t.Fatalf("default = %v", got)
	}
}

func TestAddBoardsStoresTheRegion(t *testing.T) {
	repo := &fakeRepo{insertErr: boardcatalog.ErrDuplicateBoard}
	addBoards(context.Background(), repo, "lever", "eu", []entry{{Company: "Acme", Board: "acme"}})
	if len(repo.inserted) != 1 || repo.inserted[0].Region != "eu" {
		t.Fatalf("inserted = %+v, want region eu", repo.inserted)
	}
}
