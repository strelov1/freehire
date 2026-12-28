package search

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/strelov1/freehire/internal/platform/json"
)

// A loopback peer verifies the actual framing, independent of the client codec.
func nativePeer(t *testing.T, reply func(byte, string) (byte, string)) *Client {
	t.Helper()
	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("FREEHIRE_SEARCHDB", "1")
	t.Setenv("FREEHIRE_NATIVE_ADDR", listener.Addr().String())
	c := NewClient("http://127.0.0.1:0", "test-key")
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer func() { _ = conn.Close() }()
				_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
				for first := true; ; first = false {
					var length uint32
					if binary.Read(conn, binary.LittleEndian, &length) != nil {
						return
					}
					if length < 1 || length > 1<<20 {
						t.Errorf("invalid request size %d", length)
						return
					}
					frame := make([]byte, length)
					if _, err := io.ReadFull(conn, frame); err != nil {
						return
					}
					op, body := frame[0], string(frame[1:])
					if first && (op != 0 || body != "test-key") || !first && (op == 0 || !json.Valid(frame[1:])) {
						t.Errorf("invalid frame: op=%d first=%t", op, first)
						return
					}
					code, out := reply(op, body)
					if out == "close" {
						return
					}
					payload := len(out)
					if payload >= nativeMaxFrame {
						t.Error("oversized test payload")
						return
					}
					size := uint32(payload) + 1
					if out == "oversized" {
						size = (64 << 20) + 1
					}
					header := binary.LittleEndian.AppendUint32(nil, size)
					if _, err := conn.Write(append(append(header, code), out...)); err != nil {
						return
					}
				}
			}()
		}
	}()
	t.Cleanup(func() {
		_ = listener.Close()
		for len(c.native.idle) > 0 {
			_ = (<-c.native.idle).Close()
		}
		wg.Wait()
	})
	return c
}

func TestNativeReadPaths(t *testing.T) {
	var hellos atomic.Int64
	c := nativePeer(t, func(op byte, body string) (byte, string) {
		require := func(fragment string) {
			if !strings.Contains(body, fragment) {
				t.Errorf("op %d: missing %s in %s", op, fragment, body)
			}
		}
		switch op {
		case 0:
			hellos.Add(1)
			return 0, ""
		case 1:
			require(openJobsFilter)
			if strings.Contains(body, "public_slug") {
				return 0, `{"hits":[{"public_slug":"go","updated_at":"2026-01-01T00:00:00Z"}]}`
			}
			require(`"q":"go "`)
			require(`"attributesToSearchOn":["title"]`)
			if strings.Contains(body, `"distinct":"company_slug"`) {
				require(`"hitsPerPage":0`)
				return 0, `{"totalHits":6}`
			}
			return 0, `{"estimatedTotalHits":8,"hits":[{"id":41,"title":"Go dev"}]}`
		case 2:
			require(`"q":"acme"`)
			return 0, `{"estimatedTotalHits":1,"hits":[{"slug":"acme"}]}`
		case 3:
			require(`"federation"`)
			require(`"q":"go "`)
			require(`"q":"rust "`)
			require(openJobsFilter)
			if strings.Contains(body, "__searchdb_distinct") {
				return 0, `{"estimatedTotalHits":7}`
			}
			return 0, `{"estimatedTotalHits":12,"hits":[{"id":42}]}`
		case 5:
			require(`"q":"eng"`)
			return 0, `{"hits":[{"term":"engineer"}]}`
		default:
			t.Errorf("unexpected op %d", op)
			return 1, `{}`
		}
	})
	ctx := context.Background()
	jobs, err := c.Search(ctx, SearchParams{Query: "title:go", Limit: 1})
	if err != nil || jobs.Total != 8 || len(jobs.Hits) != 1 || jobs.Hits[0].ID != 41 || jobs.Hits[0].Title != "Go dev" {
		t.Fatalf("jobs: %+v %v", jobs, err)
	}
	jobs, err = c.Search(ctx, SearchParams{Query: "go OR rust"})
	if err != nil || jobs.Total != 12 || len(jobs.Hits) != 1 || jobs.Hits[0].ID != 42 {
		t.Fatalf("multi: %+v %v", jobs, err)
	}
	if n, err := c.DistinctCount(ctx, "title:go", nil, "company_slug"); err != nil || n != 6 {
		t.Fatalf("distinct: %d %v", n, err)
	}
	if n, err := c.DistinctCount(ctx, "go OR rust", nil, "company_slug"); err != nil || n != 7 {
		t.Fatalf("multi distinct: %d %v", n, err)
	}
	companies, err := c.SearchCompanies(ctx, CompanySearchParams{Query: "acme"})
	if err != nil || companies.Total != 1 || len(companies.Hits) != 1 || companies.Hits[0].Slug != "acme" {
		t.Fatalf("companies: %+v %v", companies, err)
	}
	suggest, err := SearchSuggestions[map[string]string](ctx, c, "eng", "", 1)
	if err != nil || len(suggest) != 1 || suggest[0]["term"] != "engineer" {
		t.Fatalf("suggestions: %+v %v", suggest, err)
	}
	docs, err := c.ListFreshSitemapPage(ctx, 0, 1)
	if err != nil || len(docs) != 1 || docs[0].Slug != "go" {
		t.Fatalf("sitemap: %+v %v", docs, err)
	}
	if hellos.Load() != 1 {
		t.Errorf("handshakes %d, want one", hellos.Load())
	}
}

func TestNativeGroupedFacets(t *testing.T) {
	var grouped atomic.Int64
	c := nativePeer(t, func(op byte, body string) (byte, string) {
		switch op {
		case 0:
			return 0, ""
		case 4:
			grouped.Add(1)
			if strings.Count(body, openJobsFilter) != 3 || strings.Count(body, "skill_ids") != 2 ||
				!strings.Contains(body, `"attr":"source"`) || !strings.Contains(body, `"attr":"regions"`) ||
				!strings.Contains(body, `"attributesToSearchOn":["title"]`) || !strings.Contains(body, `"q":"rust "`) {
				t.Errorf("grouped query: %s", body)
			}
			return 0, `{"totalHits":8,"estimatedTotalHits":8,"facetDistribution":{"source":{"whatjobs":2,"whatjobs-de":4},"regions":{"uk":3,"eu":4}},"facetStats":{"salary":{"min":12,"max":22}}}`
		case 3:
			if !strings.Contains(body, "regions IN") || strings.Contains(body, "skill_ids") {
				t.Errorf("region reduction: %s", body)
			}
			return 0, `{"estimatedTotalHits":5}`
		}
		t.Errorf("unexpected op %d", op)
		return 1, `{}`
	})
	engine := &fakeEngine{facets: answer(3)}
	WithFacetEngine(engine, func() FacetMode { return FacetModeFacetd })(c)
	reqs := []FacetReq{{Attr: "source", Filter: "skill_ids = 1"}, {Attr: "regions"}}
	got, err := c.DisjunctiveFacetCounts(context.Background(), "title:go OR rust", reqs, "skill_ids = 1")
	if err != nil || got.Total != 8 || got.Facets["source"]["whatjobs"] != 6 || got.Facets["regions"]["eu"] != 5 || got.Stats["salary"].Max != 22 {
		t.Fatalf("grouped: %+v %v", got, err)
	}
	got, err = c.DisjunctiveFacetCounts(context.Background(), "", reqs[:1], nil)
	if err != nil || got.Total != 3 || engine.calls.Load() != 2 || grouped.Load() != 1 {
		t.Fatalf("facetd: %+v %v", got, err)
	}
}

func TestNativeErrorsAndReconnect(t *testing.T) {
	var calls atomic.Int64
	c := nativePeer(t, func(op byte, body string) (byte, string) {
		if op == 0 {
			return 0, ""
		}
		switch calls.Add(1) {
		case 1:
			return 1, `{"message":"bad query"}`
		case 2:
			return 0, "close"
		case 3:
			return 2, `{"message":"busy"}`
		case 4:
			return 3, `{"message":"missing index"}`
		default:
			return 0, "oversized"
		}
	})
	ctx := context.Background()
	if _, err := c.Search(ctx, SearchParams{}); !errors.Is(err, ErrBadQuery) {
		t.Fatalf("bad query: %v", err)
	}
	if _, err := c.Search(ctx, SearchParams{}); !errors.Is(err, ErrBusy) || !IsUnavailable(err) {
		t.Fatalf("busy after reconnect: %v", err)
	}
	if hits, err := SearchSuggestions[string](ctx, c, "go", "", 1); err != nil || hits != nil {
		t.Fatalf("missing: %v %v", hits, err)
	}
	if _, err := c.Search(ctx, SearchParams{}); !IsUnavailable(err) || calls.Load() != 5 {
		t.Fatalf("oversize: %v, calls %d", err, calls.Load())
	}
}

func TestNativeCancellationAndPoolLimit(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c := nativePeer(t, func(op byte, body string) (byte, string) {
		if op == 0 {
			return 0, ""
		}
		cancel()
		return 0, "close"
	})
	if _, err := c.Search(ctx, SearchParams{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("in-flight: %v", err)
	}
	if len(c.native.idle) != 0 {
		t.Fatal("canceled socket was reused")
	}
	for range cap(c.native.slots) {
		c.native.slots <- struct{}{}
	}
	wait, done := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer done()
	if _, err := c.Search(wait, SearchParams{}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("pool: %v", err)
	}
}

func TestNativeRejectedHandshake(t *testing.T) {
	c := nativePeer(t, func(op byte, _ string) (byte, string) {
		if op != 0 {
			t.Errorf("sent op %d without authentication", op)
		}
		return 1, `{}`
	})
	_, err := c.Search(context.Background(), SearchParams{})
	if err == nil || strings.Contains(err.Error(), "test-key") || len(c.native.idle) != 0 {
		t.Fatal("handshake did not fail safely")
	}
}

func TestNativeConcurrentQueries(t *testing.T) {
	var connections atomic.Int64
	c := nativePeer(t, func(op byte, body string) (byte, string) {
		if op == 0 {
			connections.Add(1)
			return 0, ""
		}
		var req struct {
			Offset int `json:"offset"`
		}
		if err := json.Unmarshal([]byte(body), &req); err != nil {
			t.Error(err)
		}
		return 0, `{"estimatedTotalHits":` + strconv.Itoa(req.Offset) + `}`
	})
	var workers sync.WaitGroup
	for i := range 4 * nativeMaxConnections {
		workers.Go(func() {
			got, err := c.Search(context.Background(), SearchParams{Offset: i + 1})
			if err != nil || got.Total != int64(i+1) {
				t.Errorf("query %d: got %d, err %v", i+1, got.Total, err)
			}
		})
	}
	workers.Wait()
	if n := connections.Load(); n > nativeMaxConnections {
		t.Errorf("opened %d connections, want <= %d", n, nativeMaxConnections)
	}
}

func TestNativeOptInAndHTTPWrites(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/indexes/jobs/search":
			if _, err := io.WriteString(w, `{"estimatedTotalHits":11}`); err != nil {
				t.Error(err)
			}
		case "/indexes/jobs/documents":
			w.WriteHeader(http.StatusAccepted)
			if _, err := io.WriteString(w, `{"taskUid":12}`); err != nil {
				t.Error(err)
			}
		default:
			t.Errorf("unexpected HTTP path %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	ctx := context.Background()
	for _, flags := range [][2]string{{"0", "127.0.0.1:0"}, {"1", ""}} {
		t.Setenv("FREEHIRE_SEARCHDB", flags[0])
		t.Setenv("FREEHIRE_NATIVE_ADDR", flags[1])
		if got, err := NewClient(srv.URL, "test-key").Search(ctx, SearchParams{}); err != nil || got.Total != 11 {
			t.Fatalf("HTTP fallback: %+v %v", got, err)
		}
	}
	t.Setenv("FREEHIRE_NATIVE_ADDR", "127.0.0.1:0")
	if err := NewClient(srv.URL, "test-key").SubmitJobs(ctx, []JobDocument{{ID: 5}}); err != nil {
		t.Fatal(err)
	}
}

func TestSearchDBOperatorRequests(t *testing.T) {
	const (
		quoted   = `"product owner" -"on site"`
		expanded = `"product" "owner" -"on site" `
		multi    = "title:" + quoted + " OR java"
	)
	type query struct {
		Text     string   `json:"q"`
		Strategy string   `json:"matchingStrategy"`
		Fields   []string `json:"attributesToSearchOn"`
	}
	for _, transport := range []string{"http", "tcp"} {
		t.Run(transport, func(t *testing.T) {
			t.Setenv("FREEHIRE_SEARCHDB", "1")
			t.Setenv("FREEHIRE_NATIVE_ADDR", "")
			// HTTP sends separate total and distribution requests for disjunctive counts.
			bodies := make(chan string, 8)
			const response = `{"hits":[],"estimatedTotalHits":1,"totalHits":1}`
			var c *Client
			if transport == "tcp" {
				c = nativePeer(t, func(op byte, body string) (byte, string) {
					if op == 0 {
						return 0, ""
					}
					bodies <- body
					return 0, response
				})
			} else {
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					b, err := io.ReadAll(r.Body)
					if err != nil {
						t.Error(err)
					}
					bodies <- string(b)
					if _, err := io.WriteString(w, response); err != nil {
						t.Error(err)
					}
				}))
				defer srv.Close()
				c = NewClient(srv.URL, "test-key")
			}
			check := func(err error, want ...query) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
				var msg struct {
					Query    string  `json:"q"`
					Strategy string  `json:"matchingStrategy"`
					Queries  []query `json:"queries"`
				}
				select {
				case body := <-bodies:
					if err := json.Unmarshal([]byte(body), &msg); err != nil {
						t.Fatal(err)
					}
				default:
					t.Fatal("missing search request")
				}
				got := msg.Queries
				if got == nil {
					got = []query{{Text: msg.Query, Strategy: msg.Strategy}}
				}
				if !reflect.DeepEqual(got, want) {
					t.Fatalf("queries = %+v, want %+v", got, want)
				}
			}
			ctx := t.Context()
			_, err := c.Search(ctx, SearchParams{Query: quoted + " backe \t", Prefix: true, AllWords: true})
			check(err, query{Text: expanded + "backe", Strategy: "all"})
			_, err = c.Search(ctx, SearchParams{Query: multi, AllWords: true})
			check(err, query{Text: expanded, Strategy: "all", Fields: []string{"title"}}, query{Text: "java ", Strategy: "all"})
			_, err = c.FacetCounts(ctx, FacetParams{Query: quoted, Facets: []string{"source"}})
			check(err, query{Text: expanded})
			_, err = c.DistinctCount(ctx, quoted, nil, "company_slug")
			check(err, query{Text: expanded})
			_, err = c.DisjunctiveFacetCounts(ctx, multi, []FacetReq{{Attr: "source"}}, nil)
			check(err, query{Text: expanded, Fields: []string{"title"}}, query{Text: "java "})
			if transport == "http" {
				check(nil, query{Text: expanded, Fields: []string{"title"}}, query{Text: "java "})
			}
		})
	}
}
