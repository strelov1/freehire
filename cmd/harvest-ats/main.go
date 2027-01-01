// Command harvest-ats is the discovery half of the domain-following harvest. It
// turns a company worklist (curated-collection datasets, or the world-universities
// directory) into companies we don't yet ingest, follows each company's website to
// its careers page, and detects the ATS board linked there via atsdetect (every
// board shape atsdetect.FromURL understands — workday/oracle/icims/taleo/cornerstone/
// smartrecruiters/greenhouse/lever/ashby/…). The detected slugs are written as
// per-provider seed files that the existing cmd/harvest-boards then validates
// against each provider's API and commits to sources/*.yml. Static fetch only —
// JS-only careers pages are skipped. Run-once host tool.
//
//	harvest-ats extract <company-slugs.txt>       # collection datasets → unmatched {name,website} JSON (stdout)
//	harvest-ats universities <company-slugs.txt>  # world-universities directory → unmatched {name,website} JSON (stdout)
//	harvest-ats eustartups <company-slugs.txt> <state.jsonl>  # eu-startups.com directory → unmatched {name,website} JSON (stdout), resumable
//	harvest-ats resolve <unmatched.json>          # → <provider>[-<region>].seed.json per board region
package main

import (
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/strelov1/freehire/internal/ingest/atsboard"
	"github.com/strelov1/freehire/internal/ingest/sources"
	"github.com/strelov1/freehire/internal/job/collections"
	"github.com/strelov1/freehire/internal/platform/json"
)

// resolveWorkers bounds the concurrent careers-page fetch fan-out. The shared
// client handles per-request timeout and 429 backoff, so this stays polite.
const resolveWorkers = 24

// perPageTimeout is an outer cap on a single careers-page fetch so a worker can't
// wedge; the sources client's own 15s transport timeout is the tighter, usual cap.
const perPageTimeout = 20 * time.Second

func main() { os.Exit(run()) }

func run() int {
	if len(os.Args) < 3 {
		log.Printf("usage: harvest-ats extract <company-slugs.txt> | universities <company-slugs.txt> | eustartups <company-slugs.txt> <state.jsonl> | resolve <unmatched.json>")
		return 2
	}
	switch os.Args[1] {
	case "extract":
		return runExtract(os.Args[2])
	case "resolve":
		return runResolve(os.Args[2])
	case "universities":
		return runUniversities(os.Args[2])
	case "eustartups":
		if len(os.Args) < 4 {
			log.Printf("usage: harvest-ats eustartups <company-slugs.txt> <state.jsonl>")
			return 2
		}
		return runEUStartups(os.Args[2], os.Args[3])
	default:
		log.Printf("harvest-ats: unknown subcommand %q", os.Args[1])
		return 2
	}
}

// universitiesDatasetURL is the Hipo world-universities directory: ~10k institutions
// with name + web pages/domains, the seed for the university-board harvest.
const universitiesDatasetURL = "https://raw.githubusercontent.com/Hipo/university-domains-list/master/world_universities_and_domains.json"

// runUniversities fetches the university directory, drops institutions already in the
// catalogue (slugs from the supplied file), and writes the unmatched ones as the same
// {name,website} JSON that `resolve` consumes.
func runUniversities(slugFile string) int {
	existing, err := readSlugSet(slugFile)
	if err != nil {
		log.Printf("harvest-ats: read slug set: %v", err)
		return 1
	}
	log.Printf("harvest-ats: %d existing company slugs", len(existing))

	body, err := fetchDataset(universitiesDatasetURL)
	if err != nil {
		log.Printf("harvest-ats: fetch university dataset: %v", err)
		return 1
	}
	sites, err := parseUniversitySites(body)
	if err != nil {
		log.Printf("harvest-ats: parse university dataset: %v", err)
		return 1
	}
	unmatched := dedupeByWebsite(filterUnmatched(sites, existing))
	log.Printf("harvest-ats: %d universities with a website, %d unmatched", len(sites), len(unmatched))
	if err := json.NewEncoder(os.Stdout).Encode(unmatched); err != nil {
		log.Printf("harvest-ats: encode: %v", err)
		return 1
	}
	return 0
}

// runExtract reads the collection datasets, parses each company's (name, website),
// drops those already in our catalogue (slugs from the supplied file), and writes
// the unmatched companies as JSON to stdout.
func runExtract(slugFile string) int {
	existing, err := readSlugSet(slugFile)
	if err != nil {
		log.Printf("harvest-ats: read slug set: %v", err)
		return 1
	}
	log.Printf("harvest-ats: %d existing company slugs", len(existing))

	var all []companySite
	for _, c := range collections.All {
		parse, ok := siteParsers[c.Slug]
		if !ok || c.Dataset == nil {
			continue
		}
		body, err := fetchDataset(c.Dataset.URL)
		if err != nil {
			log.Printf("harvest-ats: fetch %s dataset: %v", c.Slug, err)
			return 1
		}
		sites, err := parse(body)
		if err != nil {
			log.Printf("harvest-ats: parse %s dataset: %v", c.Slug, err)
			return 1
		}
		log.Printf("harvest-ats: %s: %d companies with a website", c.Slug, len(sites))
		all = append(all, sites...)
	}

	unmatched := dedupeByWebsite(filterUnmatched(all, existing))
	log.Printf("harvest-ats: %d unmatched companies with a website (from %d total)", len(unmatched), len(all))
	if err := json.NewEncoder(os.Stdout).Encode(unmatched); err != nil {
		log.Printf("harvest-ats: encode: %v", err)
		return 1
	}
	return 0
}

// runResolve follows each unmatched company's website to its ATS board and writes
// per-provider seed files of the detected slugs.
func runResolve(inputFile string) int {
	sites, err := readSites(inputFile)
	if err != nil {
		log.Printf("harvest-ats: read input: %v", err)
		return 1
	}
	log.Printf("harvest-ats: resolving %d companies (workers=%d)", len(sites), resolveWorkers)

	client := sources.NewClient()
	fetch := func(u string) (string, error) {
		ctx, cancel := context.WithTimeout(context.Background(), perPageTimeout)
		defer cancel()
		return client.GetText(ctx, u)
	}

	var (
		mu     sync.Mutex
		bySeed = map[string]map[string]seedEntry{} // seed file -> board -> entry (first wins)
		done   atomic.Int64
		jobs   = make(chan companySite)
		wg     sync.WaitGroup
	)
	record := func(h hit) {
		mu.Lock()
		defer mu.Unlock()
		seed := atsboard.SeedKey(h.provider, h.region)
		if bySeed[seed] == nil {
			bySeed[seed] = map[string]seedEntry{}
		}
		if _, seen := bySeed[seed][h.slug]; !seen {
			bySeed[seed][h.slug] = seedEntry{Board: h.slug, Company: h.company, ExpectID: h.expectID}
		}
	}
	for i := 0; i < resolveWorkers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for site := range jobs {
				if h, ok := resolve(site.Website, fetch); ok {
					h.company = site.Name
					record(h)
				} else {
					for _, h := range guessedCandidates(site) {
						record(h)
					}
				}
				if n := done.Add(1); n%200 == 0 {
					log.Printf("harvest-ats: resolved %d/%d", n, len(sites))
				}
			}
		}()
	}
	for _, s := range sites {
		jobs <- s
	}
	close(jobs)
	wg.Wait()

	total := 0
	for seed, byBoard := range bySeed {
		out := toSeedEntries(byBoard)
		name := seed + ".seed.json"
		if err := writeJSON(name, out); err != nil {
			log.Printf("harvest-ats: write %s: %v", name, err)
			return 1
		}
		log.Printf("harvest-ats: %s: %d boards -> %s", seed, len(out), name)
		total += len(out)
	}
	log.Printf("harvest-ats done: %d boards in %d seed files; run `harvest-boards <provider> <file>` to validate (a <provider>-<region> file needs -region <region> before the provider)", total, len(bySeed))
	return 0
}

// seedEntry is one resolved board written to a <provider>.seed.json. The company name
// (the source site's own name) is carried through so harvest-boards can label boards
// whose ATS API exposes no employer name (e.g. Oracle's opaque tenant hosts); its json
// tags match harvest-boards' seed item, which reads either bare slugs or {board, company}.
type seedEntry struct {
	Board   string `json:"board"`
	Company string `json:"company,omitempty"`
	// ExpectID names a posting the board must carry for harvest-boards to keep it. Set only on
	// offline-derived candidates, whose slug is a guess the platform's API can confirm or refute.
	ExpectID string `json:"expect_id,omitempty"`
}

// toSeedEntries returns the provider's entries board-sorted, so a run's output is
// deterministic regardless of goroutine completion order.
func toSeedEntries(byBoard map[string]seedEntry) []seedEntry {
	out := make([]seedEntry, 0, len(byBoard))
	for _, e := range byBoard {
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Board < out[j].Board })
	return out
}

// fetchDataset downloads a dataset URL (trusted, possibly several MB — no body cap).
func fetchDataset(url string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: status %d", url, resp.StatusCode)
	}
	return io.ReadAll(resp.Body)
}

func readSlugSet(path string) (map[string]bool, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	set := map[string]bool{}
	for _, line := range splitLines(string(data)) {
		if line != "" {
			set[line] = true
		}
	}
	return set, nil
}

func readSites(path string) ([]companySite, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var sites []companySite
	if err := json.Unmarshal(data, &sites); err != nil {
		return nil, err
	}
	return sites, nil
}

func writeJSON(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}
