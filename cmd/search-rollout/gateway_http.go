package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/subtle"
	"errors"
	"io"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/strelov1/freehire/internal/platform/json"

	"github.com/strelov1/freehire/internal/search/rollout"
)

func (g *gateway) authorized(r *http.Request) bool {
	provided := []byte(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
	return subtle.ConstantTimeCompare(provided, g.key) == 1
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"code": code, "message": message, "type": "invalid_request", "link": ""})
}

func writeReply(w http.ResponseWriter, release string, r reply) {
	if r.contentType != "" {
		w.Header().Set("Content-Type", r.contentType)
	}
	w.Header().Set(rollout.ReleaseHeader, release)
	w.WriteHeader(r.status)
	_, _ = w.Write(r.body)
}

// readBody returns the body as sent and decompressed for inspection.
func readBody(w http.ResponseWriter, r *http.Request) (raw, plain []byte, err error) {
	raw, err = io.ReadAll(http.MaxBytesReader(w, r.Body, maxRequest))
	if err != nil {
		return nil, nil, err
	}
	switch r.Header.Get("Content-Encoding") {
	case "", "identity":
		return raw, raw, nil
	case "gzip":
		reader, err := gzip.NewReader(bytes.NewReader(raw))
		if err != nil {
			return nil, nil, err
		}
		plain, err = io.ReadAll(io.LimitReader(reader, maxRequest+1))
		if err != nil || len(plain) > maxRequest {
			return nil, nil, errors.New("invalid gzip body")
		}
		return raw, plain, nil
	}
	return nil, nil, errors.New("unsupported encoding")
}

func (g *gateway) handleHTTP(writes context.Context, w http.ResponseWriter, r *http.Request) {
	path := strings.TrimRight(r.URL.Path, "/")
	if r.Method == http.MethodGet && path == "/health" {
		g.forwardRead(w, r, "", path, nil, nil)
		return
	}
	if !g.authorized(r) {
		writeError(w, http.StatusForbidden, "invalid_api_key", "invalid service key")
		return
	}
	if r.Method == http.MethodGet && path == "/rollout" {
		g.status(w, r)
		return
	}
	target := ""
	if rest, ok := strings.CutPrefix(path, "/r/"); ok {
		name, tail, _ := strings.Cut(rest, "/")
		if _, known := g.engines[name]; !known {
			writeError(w, http.StatusNotFound, "index_not_found", "unknown release")
			return
		}
		target, path = name, "/"+tail
	}
	raw, plain, err := readBody(w, r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_search_filter", err.Error())
		return
	}
	if r.Method == http.MethodGet && strings.HasPrefix(path, "/tasks/") {
		g.task(w, r, strings.TrimPrefix(path, "/tasks/"))
		return
	}
	read := r.Method == http.MethodGet || r.Method == http.MethodPost &&
		(path == "/multi-search" || strings.HasSuffix(path, "/search") ||
			strings.HasSuffix(path, "/documents/fetch") || path == "/indexes/jobs/drain-audit")
	if !read {
		g.write(writes, w, r, target, path, raw, plain)
		return
	}
	indexes := readIndexes(r.Method, path, plain)
	if target == "" && indexes != nil && r.Header.Get(rollout.ReadHeader) != "writer" {
		ctx, cancel := context.WithTimeout(r.Context(), readTimeout)
		defer cancel()
		var release string
		var result reply
		err := g.unhidden(slices.Contains(indexes, "jobs"), func() (err error) {
			release, result, err = g.answer(ctx, path, plain, indexes, func(ctx context.Context, release string, body []byte) (reply, error) {
				header := r.Header.Clone()
				header.Del("Content-Encoding")
				return g.call(ctx, release, r.Method, path, r.URL.RawQuery, header, body)
			})
			return err
		})
		switch {
		case errors.Is(err, errHidden):
			log.Printf("search-rollout: %v", err)
			writeError(w, http.StatusServiceUnavailable, "internal", "SearchDB unavailable")
		case err != nil:
			writeError(w, http.StatusBadGateway, "internal", "SearchDB unavailable")
		default:
			writeReply(w, release, result)
		}
		return
	}
	g.forwardRead(w, r, target, path, raw, plain)
}

// forwardRead sends a control read to the writer, or to an explicit standby,
// leaving hidden jobs out of the documents it returns.
func (g *gateway) forwardRead(w http.ResponseWriter, r *http.Request, target, path string, raw, plain []byte) {
	if target == "" {
		v := g.view.Load()
		if v == nil {
			writeError(w, http.StatusServiceUnavailable, "internal", "rollout state is unavailable")
			return
		}
		target = v.state.Writer
	}
	ctx, cancel := context.WithTimeout(r.Context(), readTimeout)
	defer cancel()
	if path != "/health" {
		var release context.CancelFunc
		ctx, release = g.abandonable(ctx, target)
		defer release()
	}
	jobs := readsJobs(r.Method, path, plain)
	if jobs {
		switch answers, err := g.answers(ctx, target); {
		case err != nil:
			log.Printf("search-rollout: %v", err)
			writeError(w, http.StatusServiceUnavailable, "internal", "rollout state is unavailable")
			return
		case !answers:
			writeError(w, http.StatusNotFound, "index_not_found", "this release answers no jobs reads")
			return
		}
	}
	var result reply
	var unreadable error
	err := g.unhidden(jobs, func() (err error) {
		header, body := r.Header, raw
		if jobs {
			hidden, err := g.hidden(ctx)
			if err != nil {
				return err
			}
			if len(hidden) > 0 {
				if body, unreadable = exclude(path, plain, hidden); unreadable != nil {
					return unreadable
				}
				header = r.Header.Clone()
				header.Del("Content-Encoding")
			}
		}
		result, err = g.call(ctx, target, r.Method, path, r.URL.RawQuery, header, body)
		return err
	})
	switch {
	case errors.Is(err, errHidden):
		log.Printf("search-rollout: %v", err)
		writeError(w, http.StatusServiceUnavailable, "internal", "SearchDB unavailable")
	case unreadable != nil:
		writeError(w, http.StatusBadRequest, "invalid_search_filter", unreadable.Error())
	case err != nil:
		writeError(w, http.StatusBadGateway, "internal", "SearchDB unavailable")
	default:
		writeReply(w, target, result)
	}
}

// Task IDs carry their release, so a poll after a handoff reaches the engine that
// issued them instead of an unrelated task with the same number.
func (g *gateway) encodeTask(release string, body []byte, field string) []byte {
	var payload map[string]any
	if decodeJSON(body, &payload) != nil {
		return body
	}
	number, ok := payload[field].(json.Number)
	if !ok {
		return body
	}
	uid, err := number.Int64()
	if err != nil {
		return body
	}
	payload[field] = uid*rollout.TaskIDSpace + int64(slices.Index(g.names, release))
	encoded, err := json.Marshal(payload)
	if err != nil {
		return body
	}
	return encoded
}

func (g *gateway) task(w http.ResponseWriter, r *http.Request, raw string) {
	uid, err := strconv.ParseInt(raw, 10, 64)
	index := int(uid % rollout.TaskIDSpace)
	if err != nil || uid < 0 || index >= len(g.names) {
		writeError(w, http.StatusNotFound, "task_not_found", "unknown task")
		return
	}
	release := g.names[index]
	ctx, cancel := context.WithTimeout(r.Context(), readTimeout)
	defer cancel()
	ctx, abandon := g.abandonable(ctx, release)
	defer abandon()
	result, err := g.call(ctx, release, http.MethodGet, "/tasks/"+strconv.FormatInt(uid/rollout.TaskIDSpace, 10), "", r.Header, nil)
	if err != nil {
		writeError(w, http.StatusBadGateway, "internal", "SearchDB unavailable")
		return
	}
	if result.ok() {
		result.body = g.encodeTask(release, result.body, "uid")
	}
	writeReply(w, release, result)
}
