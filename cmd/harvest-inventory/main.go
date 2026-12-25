// Command harvest-inventory extracts ATS candidates from streamed job JSON without
// network access. -sources emits the aggregator taxonomy; -boards emits catalogue
// deduplication keys. The operator's daily harvest uses all three modes.
package main

import (
	"errors"
	"flag"
	"fmt"
	"html"
	"io"
	"os"
	"sort"
	"strings"

	"github.com/strelov1/freehire/internal/ingest/atsboard"
	"github.com/strelov1/freehire/internal/ingest/sources"
	"github.com/strelov1/freehire/internal/platform/json"
	"github.com/strelov1/freehire/internal/platform/regexp"
)

type inventoryRow struct {
	ID             int64  `json:"id"`
	Source         string `json:"source"`
	Provider       string `json:"provider"`
	Board          string `json:"board"`
	Region         string `json:"region"`
	Company        string `json:"company"`
	URL            string `json:"url"`
	ApplicationURL string `json:"application_url"`
	Description    string `json:"description"`
	Private        bool   `json:"is_private"`
}

type candidate struct {
	Provider string `json:"provider"`
	Board    string `json:"board"`
	Region   string `json:"region,omitempty"`
	Company  string `json:"company"`
	ExpectID string `json:"expect_id,omitempty"`
	Key      string `json:"key"`
	JobID    int64  `json:"job_id"`
	Source   string `json:"source"`
	URL      string `json:"url"`
}

var inventoryURL = regexp.MustCompile("https?://[^\\s<>\"'`\\\\]+")

func main() {
	taxonomy := flag.Bool("sources", false, "print aggregator provider names as JSON")
	boards := flag.Bool("boards", false, "read catalogue rows and emit board deduplication keys")
	flag.Parse()
	if *taxonomy {
		reg := sources.Taxonomy()
		var names []string
		for p := range reg {
			if sources.ProviderKind(reg, p) == sources.KindAggregator {
				names = append(names, p)
			}
		}
		sort.Strings(names)
		if err := json.NewEncoder(os.Stdout).Encode(names); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if err := extract(os.Stdin, os.Stdout, *boards); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func extract(in io.Reader, out io.Writer, boards bool) error {
	dec := json.NewDecoder(in)
	enc := json.NewEncoder(out)
	reg := sources.Taxonomy()
	for {
		var row inventoryRow
		if err := dec.Decode(&row); errors.Is(err, io.EOF) {
			return nil
		} else if err != nil {
			return err
		}
		if boards {
			key, ok := sources.BoardDedupeKey(sources.CompanyEntry{Provider: row.Provider, Board: row.Board, Region: row.Region})
			if ok {
				if err := enc.Encode(key); err != nil {
					return err
				}
			}
			continue
		}
		if row.Private || sources.ProviderKind(reg, row.Source) != sources.KindAggregator {
			continue
		}
		text := html.UnescapeString(row.Description + " " + row.URL + " " + row.ApplicationURL)
		seen := map[string]bool{}
		for _, raw := range inventoryURL.FindAllString(text, -1) {
			raw = strings.TrimRight(raw, ".,);]}")
			provider, board, _, ok := atsboard.Recognize(raw)
			if !ok {
				continue
			}
			// A regional board (Lever EU, MokaHR r1) is a different board from its default-region
			// namesake: it carries its region, which keys it apart and which the harvest passes to
			// harvest-boards -region so the probe asks that region's hosts.
			region := atsboard.Region(raw)
			key, ok := sources.BoardDedupeKey(sources.CompanyEntry{Provider: provider, Board: board, Region: region})
			if !ok || seen[key+"\x00"+atsboard.PostingID(provider, raw)] {
				continue
			}
			seen[key+"\x00"+atsboard.PostingID(provider, raw)] = true
			c := candidate{Provider: provider, Board: board, Region: region, Company: row.Company, ExpectID: atsboard.PostingID(provider, raw), Key: key, JobID: row.ID, Source: row.Source, URL: raw}
			if err := enc.Encode(c); err != nil {
				return err
			}
		}
	}
}
