//go:build integration

package main

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/strelov1/freehire/internal/platform/json"
	"github.com/strelov1/freehire/internal/search/search"
)

type auditRequest struct {
	IDs    []int64
	Offset *int64
	Fields []string
	Limit  int
}

// fakeSearchDB is the only simulated peer. Claims, requeues, acknowledgements and
// writer exclusion use the migrated Postgres database and the worker's stores.
type fakeSearchDB struct {
	url                                  string
	position                             search.JobsPosition
	saves                                []search.JobsCheckpoint
	calls                                []string // read, save, audit, index, mark, delete
	indexed, closed, duplicates, removed []int64
	tasks                                int

	audit  func(auditRequest) []auditSearchDBDocument // nil: the engine returns no documents
	refuse func(call string, ids []int64) int         // a status other than 0 rejects the request
	lose   string                                     // the call that is carried out but never answered
	onCall func(call string)
}

func newFakeSearchDB(t *testing.T, position search.JobsPosition) *fakeSearchDB {
	t.Helper()
	t.Setenv("FREEHIRE_SEARCHDB", "1")
	t.Setenv("FREEHIRE_NATIVE_ADDR", "")
	f := &fakeSearchDB{position: position}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Header.Get("Authorization") != "Bearer test" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if uid, ok := strings.CutPrefix(req.URL.Path, "/tasks/"); ok {
			n, err := strconv.Atoi(uid)
			if err != nil {
				t.Error(err)
			}
			_, _ = fmt.Fprintf(w, `{"uid":%d,"indexUid":"jobs","status":"succeeded"}`, n)
			return
		}
		body, err := io.ReadAll(req.Body)
		if err != nil {
			t.Error(err)
		}
		f.serve(t, w, req, body)
	}))
	t.Cleanup(server.Close)
	f.url = server.URL
	return f
}

func (f *fakeSearchDB) serve(t *testing.T, w http.ResponseWriter, req *http.Request, body []byte) {
	t.Helper()
	decode := func(data []byte, out any) {
		if err := json.Unmarshal(data, out); err != nil {
			t.Errorf("decode %s %q: %v", req.URL.Path, data, err)
		}
	}
	var call string
	var ids []int64
	var audit auditRequest
	switch req.Method + " " + req.URL.Path {
	case "GET /indexes/jobs/drain-position":
		call = "read"
	case "PUT /indexes/jobs/drain-position":
		call = "save"
	case "POST /indexes/jobs/drain-audit":
		call = "audit"
		decode(body, &audit)
		if (audit.Offset != nil) == (audit.IDs != nil) || !slices.Equal(audit.Fields, []string{"id", "updated_at", "is_closed", "is_duplicate"}) {
			t.Errorf("invalid audit request %+v", audit)
		}
	case "POST /indexes/jobs/documents":
		call = "index"
		for line := range strings.Lines(string(body)) {
			var doc struct{ ID int64 }
			decode([]byte(line), &doc)
			ids = append(ids, doc.ID)
		}
	case "POST /indexes/jobs/documents/edit":
		call = "mark"
		var edit struct{ Filter string }
		decode(body, &edit)
		_, list, _ := strings.Cut(edit.Filter, "[")
		list, _, _ = strings.Cut(list, "]")
		decode([]byte("["+list+"]"), &ids)
		if strings.Contains(edit.Filter, "is_duplicate") {
			call = "mark duplicate"
		}
	case "POST /indexes/jobs/documents/delete-batch":
		call = "delete"
		var keys []string
		decode(body, &keys)
		for _, key := range keys {
			id, err := strconv.ParseInt(key, 10, 64)
			if err != nil {
				t.Error(err)
			}
			ids = append(ids, id)
		}
	default:
		t.Errorf("unexpected request %s %s", req.Method, req.URL.Path)
		w.WriteHeader(http.StatusNotFound)
		return
	}
	f.calls = append(f.calls, call)
	if f.onCall != nil {
		f.onCall(call)
	}
	if f.refuse != nil {
		if status := f.refuse(call, ids); status != 0 {
			w.WriteHeader(status)
			return
		}
	}

	var reply any
	switch call {
	case "read":
		reply = f.position
	case "save":
		var c search.JobsCheckpoint
		decode(body, &c)
		if c.From != f.position {
			w.WriteHeader(http.StatusConflict)
			return
		}
		f.saves = append(f.saves, c)
		f.position = search.JobsPosition{Instance: c.From.Instance, Source: c.Source, Seq: c.Seq, After: c.After, Offset: c.Offset,
			Guarded: c.From.Guarded && !c.Ready}
		reply = f.position
	case "audit":
		docs := []auditSearchDBDocument{}
		if f.audit != nil {
			docs = f.audit(audit)
		}
		reply = map[string]any{"results": docs}
	default:
		switch call {
		case "index":
			f.indexed = append(f.indexed, ids...)
		case "mark":
			f.closed = append(f.closed, ids...)
		case "mark duplicate":
			f.duplicates = append(f.duplicates, ids...)
		case "delete":
			f.removed = append(f.removed, ids...)
		}
		f.tasks++
		w.WriteHeader(http.StatusAccepted)
		reply = map[string]any{"taskUid": f.tasks, "indexUid": "jobs", "status": "succeeded"}
	}
	if call == f.lose {
		panic(http.ErrAbortHandler)
	}
	if err := json.NewEncoder(w).Encode(reply); err != nil {
		t.Error(err)
	}
}

// inSync makes the audit find an index that agrees with Postgres, so it queues nothing.
func inSync(t *testing.T, pool *pgxpool.Pool) func(auditRequest) []auditSearchDBDocument {
	t.Helper()
	return func(q auditRequest) []auditSearchDBDocument {
		docs := []auditSearchDBDocument{}
		rows, err := pool.Query(t.Context(), `SELECT id, date_trunc('second', updated_at), closed_at IS NOT NULL, duplicate_of IS NOT NULL
			FROM jobs WHERE id=ANY($1) AND NOT is_private`, q.IDs)
		if err != nil {
			t.Error(err)
			return docs
		}
		var d auditSearchDBDocument
		if _, err := pgx.ForEachRow(rows, []any{&d.ID, &d.UpdatedAt, &d.IsClosed, &d.IsDuplicate}, func() error {
			docs = append(docs, d)
			return nil
		}); err != nil {
			t.Error(err)
		}
		return docs
	}
}
