package search

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/strelov1/freehire/internal/platform/json"
)

// Run real SDK requests against a pair of task queues. Record swaps independently
// from uploads so an unconfirmed batch on either side can be caught before publish.
type dailyEngine struct {
	mu           sync.Mutex
	fault        string
	pk           string
	uploads      []string
	swaps, drops int
}

func (e *dailyEngine) writer(t *testing.T, live string) *Client {
	t.Helper()
	staging := live + "_rebuild"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		e.mu.Lock()
		defer e.mu.Unlock()
		if r.Header.Get("Authorization") != "Bearer "+live {
			t.Error("missing engine auth")
		}
		w.Header().Set("Content-Type", "application/json")
		path := r.URL.Path
		if strings.HasPrefix(path, "/tasks/") {
			id, err := strconv.Atoi(strings.TrimPrefix(path, "/tasks/"))
			if err != nil {
				t.Error(err)
				return
			}
			index, status := staging, "succeeded"
			switch id {
			case 1:
				index = live
			case 2:
				if e.fault == "drop" {
					status = "canceled"
				}
			case 5:
				switch e.fault {
				case "batch":
					status = "failed"
				case "wrong index":
					index = live
				case "wrong task":
					id++
				}
			case 6:
				index = live
				if e.fault == "swap" {
					status = "failed"
				}
			}
			_, _ = fmt.Fprintf(w, `{"uid":%d,"indexUid":%q,"status":%q}`, id, index, status)
			return
		}
		id, index := 4, staging
		switch {
		case path == "/indexes":
			var cfg struct{ UID, PrimaryKey string }
			if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
				t.Error(err)
			}
			if cfg.PrimaryKey != e.pk {
				t.Errorf("got key %s, want %s", cfg.PrimaryKey, e.pk)
			}
			switch cfg.UID {
			case live:
				id, index = 1, live
			case staging:
				id = 3
			default:
				t.Errorf("unexpected index %s", cfg.UID)
			}
		case path == "/indexes/"+staging && r.Method == http.MethodDelete:
			e.drops++
			id = 2
		case strings.HasPrefix(path, "/indexes/"+staging+"/settings"):
		case path == "/indexes/"+staging+"/documents":
			if r.URL.Query().Get("primaryKey") != e.pk {
				t.Errorf("bad primary key in %v", r.URL)
			}
			body, err := io.ReadAll(r.Body)
			if err != nil {
				t.Error(err)
			}
			e.uploads = append(e.uploads, string(body))
			id = 5
			if e.fault == "missing" {
				id = 0
			}
		case path == "/swap-indexes":
			e.swaps++
			id, index = 6, live
			if e.fault == "redirect" {
				http.Redirect(w, r, "/unexpected", http.StatusTemporaryRedirect)
				return
			}
		default:
			t.Errorf("unexpected request %s %s", r.Method, path)
		}
		w.WriteHeader(http.StatusAccepted)
		_, _ = fmt.Fprintf(w, `{"taskUid":%d,"indexUid":%q,"status":"enqueued"}`, id, index)
	}))
	t.Cleanup(srv.Close)
	return newConfirmedWriter(srv.URL, live)
}

func TestDailyRebuild(t *testing.T) {
	t.Setenv("FREEHIRE_SEARCHDB", "1")
	for _, tc := range []struct {
		primary, backup string
		swaps           int
	}{
		{"", "", 2}, {"", "batch", 0}, {"batch", "", 0}, {"", "wrong index", 0}, {"", "missing", 0},
		{"", "wrong task", 0}, {"", "drop", 0}, {"swap", "", 1}, {"", "swap", 2}, {"", "redirect", 2},
	} {
		for _, index := range []string{"companies", "suggestions"} {
			t.Run(index+"/"+tc.primary+"-"+tc.backup, func(t *testing.T) {
				pk := "id"
				if index == "companies" {
					pk = "slug"
				}
				a, b := &dailyEngine{pk: pk, fault: tc.primary}, &dailyEngine{pk: pk, fault: tc.backup}
				w := &JobWriters{Primary: a.writer(t, index), Rollback: b.writer(t, index)}
				ctx := t.Context()
				var r *Rebuild
				var push func() error
				if index == "companies" {
					c := w.NewCompanyRebuild()
					r = c.Rebuild
					push = func() error { return c.Push(ctx, []CompanyDocument{{Slug: "pilot", JobCount: 3}}) }
				} else {
					r = w.NewSuggestRebuild()
					push = func() error { return r.PushAny(ctx, []map[string]any{{"id": "abc", "jobs": 3, "searches": 14}}) }
				}
				err := r.Prepare(ctx)
				if err == nil {
					err = push()
				}
				if err == nil {
					err = r.Promote(ctx)
				}
				if (err != nil) != (tc.primary != "" || tc.backup != "") {
					t.Fatalf("unexpected result %v", err)
				}
				if e := r.Cleanup(ctx); e != nil {
					t.Fatal(e)
				}
				a.mu.Lock()
				defer a.mu.Unlock()
				b.mu.Lock()
				defer b.mu.Unlock()
				if a.swaps+b.swaps != tc.swaps {
					t.Errorf("swaps %d/%d, want %d total", a.swaps, b.swaps, tc.swaps)
				}
				if tc.backup != "drop" && (len(a.uploads) != 1 || !slices.Equal(a.uploads, b.uploads) || a.drops != 2 || b.drops != 2) {
					t.Errorf("batches %d/%d and deletes %d/%d", len(a.uploads), len(b.uploads), a.drops, b.drops)
				}
			})
		}
	}
}

func TestDailyCleanupMirrorHasFullBudget(t *testing.T) {
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete || r.URL.Path != "/indexes/companies_rebuild" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		<-r.Context().Done()
	}))
	defer slow.Close()
	backup := &dailyEngine{pk: "slug"}
	w := &JobWriters{
		Primary:  newConfirmedWriter(slow.URL, "test"),
		Rollback: backup.writer(t, "companies"),
	}
	r := w.NewCompanyRebuild()
	r.rebuild = w.Primary.manager.Index(companyRebuildUID)
	r.mirror.rebuild = w.Rollback.manager.Index(companyRebuildUID)

	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	if err := r.Cleanup(ctx); err == nil || ctx.Err() == nil {
		t.Fatalf("expected primary timeout, got %v", err)
	}
	backup.mu.Lock()
	defer backup.mu.Unlock()
	if backup.drops != 1 || r.mirror.rebuild != nil || r.rebuild == nil {
		t.Errorf("only the timed-out primary should need a retry, mirror deletes = %d", backup.drops)
	}
}
