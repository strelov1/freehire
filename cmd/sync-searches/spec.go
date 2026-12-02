package main

import (
	"bytes"
	"fmt"
	"os"
	"sort"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/strelov1/freehire/internal/ingest/boardcatalog"
	"github.com/strelov1/freehire/internal/ingest/sources"
)

// spec is the shared keyword file: blocks of providers × keywords × regions.
type spec struct {
	// Groups only holds YAML anchors (`it: &it [...]`) that blocks reference; it is not read.
	Groups   yaml.Node `yaml:"groups"`
	Searches []block   `yaml:"searches"`
}

// block expands to one board per provider, keyword and region. Keywords may nest one level,
// so a YAML anchor naming a keyword group (`keywords: [*it, rust developer]`) splices in.
type block struct {
	Providers []string          `yaml:"providers"`
	Keywords  []yaml.Node       `yaml:"keywords"`
	Regions   []string          `yaml:"regions"`
	Tenants   map[string]string `yaml:"tenants"`
}

// desired is what the file asks for, and which providers it owns.
type desired struct {
	Boards  []boardcatalog.InsertInput
	Managed map[string]bool
}

func loadSpec(path string) (desired, error) {
	raw, err := os.ReadFile(path) //nolint:gosec // G304: the operator names the file on the command line
	if err != nil {
		return desired{}, err
	}
	return parseSpec(raw, sources.Taxonomy())
}

func parseSpec(raw []byte, registry map[string]sources.Source) (desired, error) {
	var s spec
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	if err := dec.Decode(&s); err != nil {
		return desired{}, fmt.Errorf("parse: %w", err)
	}
	out := desired{Managed: map[string]bool{}}
	seen := map[string]bool{}
	for i, b := range s.Searches {
		keywords, err := flattenKeywords(b.Keywords)
		if err != nil {
			return desired{}, fmt.Errorf("searches[%d]: %w", i, err)
		}
		if len(b.Providers) == 0 || len(keywords) == 0 {
			return desired{}, fmt.Errorf("searches[%d]: providers and keywords are required", i)
		}
		regions := b.Regions
		if len(regions) == 0 {
			regions = []string{""} // no regions: the provider's default (whole country / account)
		}
		for _, p := range b.Providers {
			p = strings.TrimSpace(p)
			if regionRequired[p] && len(b.Regions) == 0 {
				return desired{}, fmt.Errorf("searches[%d]: %s needs regions", i, p)
			}
			out.Managed[p] = true
			for _, k := range keywords {
				for _, r := range regions {
					in := boardcatalog.InsertInput{
						Provider: p, Board: k, Region: strings.TrimSpace(r),
						Company: strings.Join(strings.Fields(p+" "+r+" "+k), " "),
						Tenants: b.Tenants, Surface: "curator",
					}
					key := boardKey(in.Provider, in.Board, in.Region)
					if seen[key] {
						continue // a later block repeating a search keeps the first block's tenants
					}
					seen[key] = true
					if err := boardcatalog.Validate(in, registry); err != nil {
						return desired{}, fmt.Errorf("searches[%d] %s %q %q: %w", i, p, k, r, err)
					}
					out.Boards = append(out.Boards, in)
				}
			}
		}
	}
	if len(out.Boards) == 0 {
		// An empty file would retire every managed board; refuse it outright.
		return desired{}, fmt.Errorf("no searches in file")
	}
	return out, nil
}

func flattenKeywords(nodes []yaml.Node) ([]string, error) {
	var out []string
	for _, n := range nodes {
		var list []string
		var one string
		switch {
		case n.Decode(&one) == nil:
			list = []string{one}
		case n.Decode(&list) == nil:
		default:
			return nil, fmt.Errorf("keywords: line %d is neither a string nor a list of strings", n.Line)
		}
		for _, k := range list {
			if k = strings.TrimSpace(k); k != "" {
				out = append(out, k)
			}
		}
	}
	return out, nil
}

// boardKey folds case in board and region alike, as the inserter's duplicate check does, so a
// re-capitalised region in the file neither adds a duplicate nor retires the stored board.
func boardKey(provider, board, region string) string {
	return provider + "\x00" + strings.ToLower(strings.TrimSpace(board)) + "\x00" + strings.ToLower(strings.TrimSpace(region))
}

// regionRequired names the providers whose search cannot run without a location; Validate does
// not know it, and such a board would sit pending forever in place of the regional ones.
var regionRequired = map[string]bool{"linkedin": true}

// syncPlan is the difference between the file and the live catalogue.
type syncPlan struct {
	Add    []boardcatalog.InsertInput
	Retire []boardcatalog.Board
}

// planSync compares the file with the live boards of each managed provider. Only curator rows
// are the file's to retire: a board a user submitted stays whatever the file says.
func planSync(want desired, live map[string][]boardcatalog.Board) syncPlan {
	var p syncPlan
	have := map[string]bool{}
	wanted := map[string]bool{}
	for _, in := range want.Boards {
		wanted[boardKey(in.Provider, in.Board, in.Region)] = true
	}
	providers := make([]string, 0, len(want.Managed))
	for prov := range want.Managed {
		providers = append(providers, prov)
	}
	sort.Strings(providers)
	for _, prov := range providers {
		for _, b := range live[prov] {
			key := boardKey(b.Provider, b.Board, b.Region)
			have[key] = true
			if !wanted[key] && b.Surface == "curator" && b.SubmittedBy == nil {
				p.Retire = append(p.Retire, b)
			}
		}
	}
	for _, in := range want.Boards {
		if !have[boardKey(in.Provider, in.Board, in.Region)] {
			p.Add = append(p.Add, in)
		}
	}
	return p
}
