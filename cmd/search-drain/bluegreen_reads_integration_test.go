//go:build integration

package main

import (
	"fmt"
	"io"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/strelov1/freehire/internal/platform/json"

	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/search/rollout"
	"github.com/strelov1/freehire/internal/search/search"
)

// Source changes and what each engine and the gateway show for them.

func (b *blueGreen) addJob(ext, title, company string) int64 {
	id := seedJob(b.t, b.pool, ext, title, company, "fp-"+ext, []string{"Lisbon"}, nil)
	enqueue(b.t, b.pool, id)
	b.tracked[id] = true
	return id
}

func (b *blueGreen) pick(ext string) int64 {
	b.t.Helper()
	var id int64
	b.ok(b.pool.QueryRow(b.ctx, "SELECT id FROM jobs WHERE external_id=$1", ext).Scan(&id))
	return id
}

func (b *blueGreen) closeJob(id int64) int64 {
	_, err := db.New(b.pool).CloseJobByID(b.ctx, id)
	b.ok(err)
	return id
}

// mutate changes the source the way crawlers and moderation do: arrivals, an
// edit, a closure, a reopening and a physical removal. It returns the removals.
func (b *blueGreen) mutate(label string, n int) []int64 {
	b.t.Helper()
	for i := range 3 {
		b.addJob(fmt.Sprintf("%s-%d", label, i), fmt.Sprintf("Engineer %s %d", label, i), "co-4")
	}
	edited := b.pick(fmt.Sprintf("seed-%02d", n))
	b.exec("UPDATE jobs SET title=$2, updated_at=clock_timestamp() WHERE id=$1", edited, "Data Engineer "+label)
	enqueue(b.t, b.pool, edited)
	closed := b.closeJob(b.pick(fmt.Sprintf("seed-%02d", 10+n)))
	deleted := b.closeJob(b.pick(fmt.Sprintf("seed-%02d", 20+n)))
	b.exec("DELETE FROM jobs WHERE id=$1", deleted)
	if n > 1 {
		reopened := b.pick(fmt.Sprintf("seed-%02d", 10+n-1))
		if b.traffic != nil {
			b.traffic.revive(reopened)
		}
		b.exec("UPDATE jobs SET closed_at=NULL, closed_reason='', updated_at=clock_timestamp() WHERE id=$1", reopened)
		enqueue(b.t, b.pool, reopened)
	}
	return []int64{closed, deleted}
}

// settle waits until the writer drained its queues and the standby attested a
// boundary taken afterwards.
func (b *blueGreen) settle(standby, writer string) {
	b.t.Helper()
	b.eventually(30*time.Second, "writer "+writer+" drains", func() string {
		if n := b.count("SELECT (SELECT count(*) FROM search_outbox) + (SELECT count(*) FROM search_delete_outbox)"); n != 0 {
			return fmt.Sprintf("%d queued", n)
		}
		return ""
	})
	var since time.Time
	b.ok(b.pool.QueryRow(b.ctx, "SELECT clock_timestamp()").Scan(&since))
	b.eventually(30*time.Second, standby+" catches up", func() string {
		target := b.target(standby)
		if target.Error != "" || target.BoundaryAt == nil || !target.BoundaryAt.After(since) {
			return fmt.Sprintf("%+v", target)
		}
		return ""
	})
}

// truth and listing describe the listed jobs: all of them by ID and title, or,
// past one page, the tracked ones plus the total under ID 0.
func (b *blueGreen) truth() map[int64]string {
	b.t.Helper()
	const listed = "closed_at IS NULL AND duplicate_of IS NULL AND NOT is_private"
	rows, err := b.pool.Query(b.ctx, "SELECT id, title FROM jobs WHERE "+listed+" AND ($1 OR id = ANY($2::bigint[]))",
		b.bulk == 0, slices.Collect(maps.Keys(b.tracked)))
	b.ok(err)
	defer rows.Close()
	out := map[int64]string{}
	for rows.Next() {
		var id int64
		var title string
		b.ok(rows.Scan(&id, &title))
		out[id] = title
	}
	b.ok(rows.Err())
	if b.bulk > 0 {
		out[0] = strconv.Itoa(b.count("SELECT count(*) FROM jobs WHERE " + listed))
	}
	return out
}

func (b *blueGreen) listing(e *engineProc) (map[int64]string, error) {
	filter := openFilter
	if b.bulk > 0 {
		ids := make([]string, 0, len(b.tracked))
		for id := range b.tracked {
			ids = append(ids, strconv.FormatInt(id, 10))
		}
		filter += " AND id IN [" + strings.Join(ids, ",") + "]"
	}
	out, _, err := b.page(e, filter, 1000)
	if err != nil || b.bulk == 0 {
		return out, err
	}
	_, total, err := b.page(e, openFilter, 1)
	out[0] = strconv.Itoa(total)
	return out, err
}

func (b *blueGreen) page(e *engineProc, filter string, limit int) (map[int64]string, int, error) {
	body := fmt.Sprintf(`{"filter":%q,"limit":%d,"attributesToRetrieve":["id","title"]}`, filter, limit)
	req, err := http.NewRequestWithContext(b.ctx, http.MethodPost, e.url()+"/indexes/jobs/search", strings.NewReader(body)) //nolint:gosec // the test's own engine
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Authorization", "Bearer "+e.key)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req) //nolint:gosec // the test's own engine
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	var reply struct {
		Hits []struct {
			ID    int64  `json:"id"`
			Title string `json:"title"`
		} `json:"hits"`
		Total int `json:"estimatedTotalHits"`
	}
	if resp.StatusCode != http.StatusOK {
		return nil, 0, fmt.Errorf("status %d", resp.StatusCode)
	}
	if err := json.NewDecoder(resp.Body).Decode(&reply); err != nil {
		return nil, 0, err
	}
	out := map[int64]string{}
	for _, hit := range reply.Hits {
		out[hit.ID] = hit.Title
	}
	return out, reply.Total, nil
}

func (b *blueGreen) listingDiff(e *engineProc) string {
	got, err := b.listing(e)
	if err != nil {
		return e.name + ": " + err.Error()
	}
	want := b.truth()
	if maps.Equal(got, want) {
		return ""
	}
	var diff []string
	for id, title := range want {
		if got[id] != title {
			diff = append(diff, fmt.Sprintf("missing %d %q (has %q)", id, title, got[id]))
		}
	}
	for id, title := range got {
		if _, ok := want[id]; !ok {
			diff = append(diff, fmt.Sprintf("extra %d %q", id, title))
		}
	}
	slices.Sort(diff)
	return fmt.Sprintf("%s differs from PostgreSQL in %d jobs: %s", e.name, len(diff), strings.Join(diff[:min(len(diff), 10)], "; "))
}

func (b *blueGreen) expectListed(when string, engines ...*engineProc) {
	b.t.Helper()
	for _, e := range engines {
		if diff := b.listingDiff(e); diff != "" {
			b.t.Fatalf("%s: %s", when, diff)
		}
	}
}

func (b *blueGreen) stillListed(e *engineProc, id int64) string {
	got, err := b.listing(e)
	if err != nil {
		return err.Error()
	}
	if _, ok := got[id]; ok {
		return "still listed"
	}
	return ""
}

// answered is a gateway reply whose body is already read.
type answered struct {
	StatusCode int
	Header     http.Header
}

func (b *blueGreen) gatewayRequest(method, path, body string, headers map[string]string) (answered, []byte, error) {
	req, err := http.NewRequestWithContext(b.ctx, method, b.gatewayURL+path, strings.NewReader(body))
	if err != nil {
		return answered{}, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+b.gatewayKey)
	req.Header.Set("Content-Type", "application/json")
	for name, value := range headers {
		req.Header.Set(name, value)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return answered{}, nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(resp.Body)
	return answered{resp.StatusCode, resp.Header}, data, err
}

func (b *blueGreen) gatewayStatus(method, path, body string, headers map[string]string) int {
	b.t.Helper()
	resp, _, err := b.gatewayRequest(method, path, body, headers)
	b.ok(err)
	return resp.StatusCode
}

func (b *blueGreen) gatewayJSON(path string, out any) {
	b.t.Helper()
	resp, data, err := b.gatewayRequest(http.MethodGet, path, "", nil)
	b.ok(err)
	if resp.StatusCode != http.StatusOK {
		b.t.Fatalf("GET %s: %d %s", path, resp.StatusCode, data)
	}
	b.ok(json.Unmarshal(data, out))
}

func searchBody(query string) string {
	return fmt.Sprintf(`{"q":%q,"filter":%q,"limit":200,"attributesToRetrieve":["id"]}`, query, openFilter)
}

func hitIDs(data []byte) ([]int64, error) {
	var reply struct {
		Hits []struct {
			ID int64 `json:"id"`
		} `json:"hits"`
	}
	if err := json.Unmarshal(data, &reply); err != nil {
		return nil, err
	}
	ids := make([]int64, len(reply.Hits))
	for i, h := range reply.Hits {
		ids[i] = h.ID
	}
	return ids, nil
}

func (b *blueGreen) gatewaySearch(query string) (string, []int64) {
	b.t.Helper()
	resp, data, err := b.gatewayRequest(http.MethodPost, "/indexes/jobs/search", searchBody(query), nil)
	b.ok(err)
	if resp.StatusCode != http.StatusOK {
		b.t.Fatalf("gateway search: %d %s", resp.StatusCode, data)
	}
	ids, err := hitIDs(data)
	b.ok(err)
	return resp.Header.Get(rollout.ReleaseHeader), ids
}

func (b *blueGreen) nativeClient() *search.Client {
	b.t.Setenv("FREEHIRE_NATIVE_ADDR", b.nativeAddr)
	client := search.NewClient(b.gatewayURL, b.gatewayKey)
	b.t.Setenv("FREEHIRE_NATIVE_ADDR", "")
	return client
}

func (b *blueGreen) nativeSearch(query string) []int64 {
	b.t.Helper()
	reply, err := b.nativeClient().Search(b.ctx, search.SearchParams{Query: query, Limit: 200})
	b.ok(err)
	ids := make([]int64, len(reply.Hits))
	for i, hit := range reply.Hits {
		ids[i] = hit.ID
	}
	return ids
}
