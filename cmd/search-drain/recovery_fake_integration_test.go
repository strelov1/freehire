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

// fakeIndex is what one of the two job indexes holds.
type fakeIndex struct {
	position                             search.JobsPosition
	saves                                []search.JobsCheckpoint
	liveSaves                            int // how many the live index had when this one saved its last
	indexed, closed, duplicates, removed []int64
}

// fakeSearchDB is the only simulated peer. Claims, requeues, acknowledgements and
// writer exclusion use the migrated Postgres database and the worker's stores.
type fakeSearchDB struct {
	url       string
	fakeIndex                       // the live one
	rebuilt   *fakeIndex            // nil: no rebuilt index
	published []search.JobsPosition // where each published index stood
	// read, save, audit, index, mark, delete and publish; "rebuilt " marks the other index
	calls []string
	tasks int

	audit  func(auditRequest) []auditSearchDBDocument // nil: the engine returns no documents
	refuse func(call string, ids []int64) int         // a status other than 0 rejects the request
	lose   string                                     // the call that is carried out but never answered
	onCall func(call string)
}

func newFakeSearchDB(t *testing.T, position search.JobsPosition) *fakeSearchDB {
	t.Helper()
	t.Setenv("FREEHIRE_SEARCHDB", "1")
	t.Setenv("FREEHIRE_NATIVE_ADDR", "")
	f := &fakeSearchDB{fakeIndex: fakeIndex{position: position}}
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
	index, prefix, uid, path := &f.fakeIndex, "", search.LiveJobs, req.URL.Path
	if rest, ok := strings.CutPrefix(path, "/indexes/"+search.RebuiltJobs+"/"); ok {
		index, prefix, uid, path = f.rebuilt, "rebuilt ", search.RebuiltJobs, "/indexes/jobs/"+rest
	}
	switch req.Method + " " + path {
	case "POST /indexes/jobs/publish":
		call = "publish"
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
	if call == "publish" {
		prefix = ""
	}
	call = prefix + call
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

	if index == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	var reply any
	switch strings.TrimPrefix(call, prefix) {
	case "read":
		reply = index.position
	case "save":
		var c search.JobsCheckpoint
		decode(body, &c)
		if c.From != index.position {
			w.WriteHeader(http.StatusConflict)
			return
		}
		index.saves = append(index.saves, c)
		index.liveSaves = len(f.saves)
		index.position = search.JobsPosition{Instance: c.From.Instance, Source: c.Source, Seq: c.Seq, After: c.After, Offset: c.Offset,
			Guarded: c.From.Guarded && !c.Ready}
		reply = index.position
	case "publish":
		var publish struct{ From search.JobsPosition }
		decode(body, &publish)
		if publish.From != index.position || index.liveSaves != len(f.saves) {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		f.published = append(f.published, publish.From)
		f.position, f.rebuilt = publish.From, nil
		f.position.Guarded = false
		reply = f.position
	case "audit":
		docs := []auditSearchDBDocument{}
		if f.audit != nil {
			docs = f.audit(audit)
		}
		reply = map[string]any{"results": docs}
	default:
		switch strings.TrimPrefix(call, prefix) {
		case "index":
			index.indexed = append(index.indexed, ids...)
		case "mark":
			index.closed = append(index.closed, ids...)
		case "mark duplicate":
			index.duplicates = append(index.duplicates, ids...)
		case "delete":
			index.removed = append(index.removed, ids...)
		}
		f.tasks++
		w.WriteHeader(http.StatusAccepted)
		reply = map[string]any{"taskUid": f.tasks, "indexUid": uid, "status": "succeeded"}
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
