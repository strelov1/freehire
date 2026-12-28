// Command harvest-role mines role.com, an aggregator whose postings all link out to the real ATS
// vacancy, for ATS boards we don't yet ingest. It walks role.com's sitemaps newest-first, follows each
// job page's outbound apply link, and resolves supported ones to a (provider, board) pair via
// atsdetect.FromURL. The distinct boards are written as per-provider seed files for cmd/harvest-boards
// to validate; role.com is a discovery layer, never a stored source. Static fetch only; run-once host tool.
//
//	harvest-role [maxDetails]   # cap on job pages fetched (default 20000)
//
// Boards saturate far faster than postings, so a bounded sample surfaces most boards. Re-run with a
// higher cap to dig deeper.
package main

import (
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"sort"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/strelov1/freehire/internal/ingest/sources"
	"github.com/strelov1/freehire/internal/platform/json"
	"github.com/strelov1/freehire/internal/platform/regexp"
)

const (
	roleBase          = "https://role.com"
	sitemapIndexURL   = roleBase + "/sitemap.xml"
	defaultMaxDetails = 20000
	detailWorkers     = 14
	// maxShards bounds how many sitemap documents (several MB each) a run downloads. The detail budget
	// is spread across shards sampled over the whole id-range, so discovery sees the catalogue's board
	// diversity rather than one retail-heavy range.
	maxShards = 150
)

func main() { os.Exit(run()) }

func run() int {
	maxDetails := defaultMaxDetails
	if len(os.Args) >= 2 {
		if n, err := strconv.Atoi(os.Args[1]); err == nil && n > 0 {
			maxDetails = n
		}
	}

	ctx := context.Background()
	client := sources.NewClient()

	idx, err := fetchBytes(sitemapIndexURL)
	if err != nil {
		log.Printf("harvest-role: sitemap index: %v", err)
		return 1
	}
	shards := jobSitemaps(sitemapLocs(idx))
	if len(shards) == 0 {
		log.Printf("harvest-role: no job sitemaps in index")
		return 1
	}
	shards = strideSample(shards, maxShards)
	perShard := maxDetails / len(shards)
	if perShard < 1 {
		perShard = 1
	}
	log.Printf("harvest-role: sampling %d job pages each across %d sitemaps (cap %d)", perShard, len(shards), maxDetails)

	var (
		mu       sync.Mutex
		boards   = map[string]map[string]string{} // seed file -> board id -> employer name
		distinct atomic.Int64
		fetched  atomic.Int64
		jobs     = make(chan string)
		wg       sync.WaitGroup
	)
	record := func(seed, board, company string) {
		mu.Lock()
		defer mu.Unlock()
		if boards[seed] == nil {
			boards[seed] = map[string]string{}
		}
		if _, seen := boards[seed][board]; !seen {
			boards[seed][board] = company
			distinct.Add(1)
		} else if boards[seed][board] == "" && company != "" {
			boards[seed][board] = company // backfill a name a later posting supplied
		}
	}
	for i := 0; i < detailWorkers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for u := range jobs {
				body, err := client.GetText(ctx, u)
				n := fetched.Add(1)
				if err == nil {
					if p, b, company, ok := classifyDetail([]byte(body)); ok {
						record(p, b, company)
					}
				}
				if n%500 == 0 {
					log.Printf("harvest-role: fetched %d job pages, %d distinct boards", n, distinct.Load())
				}
			}
		}()
	}

feed:
	for _, sm := range shards {
		body, err := fetchBytes(sm)
		if err != nil {
			log.Printf("harvest-role: sitemap %s: %v", sm, err)
			continue
		}
		for _, jobURL := range strideSample(sitemapLocs(body), perShard) {
			if int(fetched.Load()) >= maxDetails {
				break feed
			}
			jobs <- jobURL
		}
	}
	close(jobs)
	wg.Wait()

	return writeSeeds(boards)
}

// jobSitemapNum captures the integer N of a sitemap_jobs<N>.xml shard URL; higher N holds the
// freshest postings.
var jobSitemapNum = regexp.MustCompile(`sitemap_jobs(\d+)\.xml`)

// jobSitemaps keeps only the job-shard sitemaps, newest (highest-numbered) first so a capped run
// covers the freshest postings.
func jobSitemaps(locs []string) []string {
	type shard struct {
		url string
		num int
	}
	var shards []shard
	for _, u := range locs {
		if m := jobSitemapNum.FindStringSubmatch(u); m != nil {
			n, _ := strconv.Atoi(m[1])
			shards = append(shards, shard{u, n})
		}
	}
	sort.Slice(shards, func(i, j int) bool { return shards[i].num > shards[j].num })
	out := make([]string, len(shards))
	for i, s := range shards {
		out[i] = s.url
	}
	return out
}

// seedEntry is one board candidate in a seed file: the board id plus the employer name from
// role.com's JSON-LD, which harvest-boards uses where the platform API exposes none.
type seedEntry struct {
	Board   string `json:"board"`
	Company string `json:"company,omitempty"`
}

// writeSeeds writes one sorted <seed>.seed.json per seed file and logs a summary.
func writeSeeds(boards map[string]map[string]string) int {
	seeds := make([]string, 0, len(boards))
	for s := range boards {
		seeds = append(seeds, s)
	}
	sort.Strings(seeds)

	total := 0
	for _, seed := range seeds {
		byBoard := boards[seed]
		out := make([]seedEntry, 0, len(byBoard))
		for b, company := range byBoard {
			out = append(out, seedEntry{Board: b, Company: company})
		}
		sort.Slice(out, func(i, j int) bool { return out[i].Board < out[j].Board })
		name := seed + ".seed.json"
		if err := writeJSON(name, out); err != nil {
			log.Printf("harvest-role: write %s: %v", name, err)
			return 1
		}
		log.Printf("harvest-role: %s: %d boards -> %s", seed, len(out), name)
		total += len(out)
	}
	log.Printf("harvest-role done: %d boards in %d seed files; run `harvest-boards <provider> <file>` to validate (a <provider>-<region> file needs -region <region> before the provider)", total, len(seeds))
	return 0
}

func writeJSON(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

// fetchBytes GETs a sitemap whole. Sitemaps run several MB, past the sources client's GetText cap,
// so this reads the body uncapped; detail pages keep the shared client for its 429 backoff.
func fetchBytes(url string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; freehire-harvest/1.0)")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status %d", resp.StatusCode)
	}
	return io.ReadAll(resp.Body)
}
