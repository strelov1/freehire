package pipeline

import (
	"slices"
	"testing"

	"github.com/strelov1/freehire/internal/ingest/sources"
)

// OutOfScopeBoards names the boards a shard or a --board/--region run was never given: the sweep
// keeps its company and source scopes off them, so an employer on boards of several shards is
// not closed on the boards another shard owns. sources.Config.Shard and FilterBoard do the
// narrowing here, as cmd/ingest does.
func TestOutOfScopeBoards(t *testing.T) {
	catalog := []sources.CompanyEntry{
		{Company: "Instahyre small companies", Provider: "instahyre", Board: "1"},
		{Company: "Instahyre large companies", Provider: "instahyre", Board: "2"},
		{Company: "Instahyre medium companies", Provider: "instahyre", Board: "3"},
	}
	cfg := sources.Config{Provider: "instahyre", Sources: catalog}

	for _, tc := range []struct {
		name   string
		narrow func(sources.Config) sources.Config
		want   []string
	}{
		{"every board crawled", func(c sources.Config) sources.Config { return c }, nil},
		{"shard 1 of 3", func(c sources.Config) sources.Config { return c.Shard(1, 3) }, []string{"2", "3"}},
		{"shard 3 of 3", func(c sources.Config) sources.Config { return c.Shard(3, 3) }, []string{"1", "2"}},
		{"one board by hand", func(c sources.Config) sources.Config { return c.FilterBoard("2", "") }, []string{"1", "3"}},
	} {
		if got := OutOfScopeBoards(catalog, tc.narrow(cfg).Sources); !slices.Equal(got, tc.want) {
			t.Errorf("%s: OutOfScopeBoards = %q, want %q", tc.name, got, tc.want)
		}
	}
}

// A board name held in two regions is left out as soon as one of them is: external_id carries no
// region, so the crawled region's rows cannot be told from the other's, and a run that read one
// region has not read the board. A name every region of which is crawled is not left out. A
// boardless entry has no namespace to leave out, and one board is returned once however many
// entries carry it.
func TestOutOfScopeBoardsByNameAlone(t *testing.T) {
	catalog := []sources.CompanyEntry{
		{Company: "A", Provider: "market-board", Board: "6290", Region: "sg"},
		{Company: "B", Provider: "market-board", Board: "6290", Region: "my"},
		{Company: "C", Provider: "market-board", Board: "7000", Region: "sg"},
		{Company: "C", Provider: "market-board", Board: "7000", Region: "my"},
		{Company: "D", Provider: "market-board"},
		{Company: "E", Provider: "market-board", Board: "Capital_One"},
		{Company: "E again", Provider: "market-board", Board: "Capital_One", Region: "us"},
	}
	crawl := []sources.CompanyEntry{catalog[0], catalog[2], catalog[3]}
	want := []string{"6290", "Capital_One"}
	if got := OutOfScopeBoards(catalog, crawl); !slices.Equal(got, want) {
		t.Errorf("OutOfScopeBoards = %q, want %q (6290 read in one region only, 7000 in both, nothing for the boardless entry)", got, want)
	}
}

// RunStats.SkipBoards is how the boards a run was never given reach the sweep: they are added to
// the skipped boards of every provider, after whatever the run itself skipped. No boards is no
// change.
func TestRunStatsSkipBoards(t *testing.T) {
	rs := RunStats{
		"instahyre": {SkippedBoards: []string{"1"}},
		"habr":      {},
	}
	rs.SkipBoards([]string{"2", "3"})
	if got, want := rs["instahyre"].SkippedBoards, []string{"1", "2", "3"}; !slices.Equal(got, want) {
		t.Errorf("instahyre SkippedBoards = %q, want %q", got, want)
	}
	if got, want := rs["habr"].SkippedBoards, []string{"2", "3"}; !slices.Equal(got, want) {
		t.Errorf("habr SkippedBoards = %q, want %q", got, want)
	}

	rs.SkipBoards(nil)
	if got, want := rs["habr"].SkippedBoards, []string{"2", "3"}; !slices.Equal(got, want) {
		t.Errorf("after SkipBoards(nil): habr SkippedBoards = %q, want it unchanged %q", got, want)
	}
}
