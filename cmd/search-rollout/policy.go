package main

import (
	"bytes"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/strelov1/freehire/internal/platform/json"
	"github.com/strelov1/freehire/internal/platform/regexp"

	"github.com/strelov1/freehire/internal/search/rollout"
)

// liveIndexes are the collections users read.
var liveIndexes = []string{"jobs", "companies", "suggestions"}

func live(index string) bool { return slices.Contains(liveIndexes, index) }

// operation is one engine write, classified for the handoff policy.
type operation struct {
	kind  string // create, drop, settings, replace, merge, patch, delete, edit, purge, swap, publish, position
	index string
	ids   []int64 // jobs whose change the standby must apply
	// swapped is the live collection a successful swap or publication replaces.
	swapped string
	// Both the writer and its follower run the same catalogue-wide edit.
	editFilter string
	expiry     bool
}

var (
	errUnsupported = errors.New("unsupported index operation")
	// The two marker edits the Go client writes, and its freshness expiry.
	markerEdit = regexp.MustCompile(`^\(id IN \[([0-9, ]+)\]\) AND NOT is_(closed|duplicate) = true$`)
	expiryEdit = regexp.MustCompile(`^reality\.class = "fresh" AND created_ts <= [0-9]+ AND NOT is_closed = true AND NOT is_duplicate = true$`)
)

// classify reads a write. Anything it does not know is refused during an upgrade.
func classify(method, path, query string, body []byte) (operation, error) {
	if method == "POST" && path == "/swap-indexes" {
		var pairs []struct {
			Indexes []string `json:"indexes"`
		}
		if err := json.Unmarshal(body, &pairs); err != nil || len(pairs) != 1 || len(pairs[0].Indexes) != 2 {
			return operation{}, errUnsupported
		}
		a, b := pairs[0].Indexes[0], pairs[0].Indexes[1]
		base := strings.TrimSuffix(a, "_rebuild")
		if !live(base) || strings.TrimSuffix(b, "_rebuild") != base || a == b {
			return operation{}, errUnsupported
		}
		return operation{kind: "swap", index: base + "_rebuild", swapped: base}, nil
	}
	if method == "POST" && path == "/indexes" {
		var create struct {
			UID string `json:"uid"`
		}
		if err := json.Unmarshal(body, &create); err != nil || create.UID == "" {
			return operation{}, errUnsupported
		}
		return operation{kind: "create", index: create.UID}, nil
	}
	rest, ok := strings.CutPrefix(path, "/indexes/")
	if !ok {
		return operation{}, errUnsupported
	}
	index, rest, _ := strings.Cut(rest, "/")
	op := operation{index: index}
	switch {
	case index == "jobs_rebuild" && method == "POST" && rest == "publish":
		op.kind, op.swapped = "publish", "jobs"
	case method == "DELETE" && rest == "":
		op.kind = "drop"
	case (method == "PATCH" || method == "PUT" || method == "DELETE") && (rest == "settings" || strings.HasPrefix(rest, "settings/")):
		op.kind = "settings"
	case (method == "POST" || method == "PUT") && rest == "documents":
		switch {
		case slices.Contains(strings.Split(query, "&"), "skipCreation=true"):
			op.kind = "patch"
		case method == "POST":
			op.kind = "replace"
		default:
			op.kind = "merge"
		}
	case method == "POST" && rest == "documents/delete-batch":
		op.kind = "delete"
	case method == "POST" && rest == "documents/delete":
		op.kind = "purge"
	case method == "POST" && rest == "documents/edit":
		op.kind = "edit"
		if index == "jobs" {
			var edit map[string]any
			if err := decodeJSON(body, &edit); err != nil {
				return operation{}, fmt.Errorf("edit: %w", err)
			}
			op.editFilter, _ = edit["filter"].(string)
			op.expiry = expiryEdit.MatchString(op.editFilter) && edit["context"] == nil
		}
	case method == "PUT" && (index == "jobs" || index == "jobs_rebuild") && rest == "drain-position":
		op.kind = "position"
	default:
		return operation{}, errUnsupported
	}
	return op, nil
}

// affected fills the job IDs a live jobs write changes, so the standby can
// rebuild them from PostgreSQL. A write whose IDs cannot be read is refused.
func affected(op *operation, contentType string, body []byte) error {
	if op.index != "jobs" {
		return nil
	}
	switch op.kind {
	case "replace", "merge", "patch":
		ids, err := documentIDs(contentType, body)
		op.ids = ids
		return err
	case "delete":
		var raw []json.Number
		if err := decodeJSON(body, &raw); err != nil {
			return fmt.Errorf("delete batch: %w", err)
		}
		for _, value := range raw {
			id, err := value.Int64()
			if err != nil {
				return fmt.Errorf("delete batch: %w", err)
			}
			op.ids = append(op.ids, id)
		}
	case "edit":
		// The follower repeats the expiry at the writer's cutoff without job IDs.
		if op.expiry {
			return nil
		}
		match := markerEdit.FindStringSubmatch(op.editFilter)
		if match == nil {
			return errors.New("an edit without explicit job IDs cannot be replayed on the standby")
		}
		for _, field := range strings.Split(match[1], ",") {
			id, err := strconv.ParseInt(strings.TrimSpace(field), 10, 64)
			if err != nil {
				return fmt.Errorf("edit filter: %w", err)
			}
			op.ids = append(op.ids, id)
		}
	}
	return nil
}

// jobID reads one job ID as the engine does: a number, or a string of one.
func jobID(value any) (int64, error) {
	switch v := value.(type) {
	case json.Number:
		return v.Int64()
	case string:
		return strconv.ParseInt(v, 10, 64)
	}
	return 0, errors.New("not a job ID")
}

// jobIDs reads a list of job IDs; a missing list is empty.
func jobIDs(value any) ([]int64, error) {
	list, ok := value.([]any)
	if !ok && value != nil {
		return nil, errors.New("not a list of job IDs")
	}
	ids := make([]int64, len(list))
	for i, item := range list {
		id, err := jobID(item)
		if err != nil {
			return nil, err
		}
		ids[i] = id
	}
	return ids, nil
}

// documentIDs reads the IDs by the exact key the engine reads: a struct would
// take "ID" for "id".
func documentIDs(contentType string, body []byte) ([]int64, error) {
	var docs []map[string]any
	if strings.HasPrefix(contentType, "application/x-ndjson") || strings.HasPrefix(contentType, "application/ndjson") {
		dec := json.NewDecoder(bytes.NewReader(body))
		dec.UseNumber()
		for {
			var doc map[string]any
			if err := dec.Decode(&doc); errors.Is(err, io.EOF) {
				break
			} else if err != nil {
				return nil, fmt.Errorf("documents: %w", err)
			}
			docs = append(docs, doc)
		}
	} else {
		// The engine takes a single document as a batch of one.
		if one := bytes.TrimSpace(body); len(one) > 0 && one[0] == '{' {
			body = slices.Concat([]byte("["), one, []byte("]"))
		}
		if err := decodeJSON(body, &docs); err != nil {
			return nil, fmt.Errorf("documents: %w", err)
		}
	}
	ids := make([]int64, 0, len(docs))
	for _, doc := range docs {
		id, err := jobID(doc["id"])
		if err != nil {
			return nil, errors.New("document without an integer id")
		}
		ids = append(ids, id)
	}
	return ids, nil
}

// producer is what a write request says about its sender.
type producer struct {
	release string // FREEHIRE_SEARCHDB_RELEASE, empty when unknown
	epoch   int64  // set by the queue consumer, zero otherwise
}

// allowWriter decides a write on the default route, which reaches the writer.
func allowWriter(state rollout.State, from producer, op operation) error {
	if from.epoch != 0 && (from.epoch != state.Epoch || from.release != state.Writer) {
		return fmt.Errorf("release %q epoch %d no longer owns writes: %q holds epoch %d",
			from.release, from.epoch, state.Writer, state.Epoch)
	}
	if !state.Active() {
		return nil
	}
	refuse := func(reason string) error { return fmt.Errorf("refused during a SearchDB upgrade: %s", reason) }
	switch op.kind {
	case "create":
		if op.index == "jobs_rebuild" {
			return refuse("a full jobs rebuild would not reach the standby")
		}
	case "drop":
		if live(op.index) {
			return refuse("dropping a live index")
		}
	case "settings":
		if live(op.index) || op.index == "jobs_rebuild" {
			return refuse("settings changes cannot be replayed on the standby")
		}
	case "replace", "merge":
		if op.index == "jobs" && from.release != state.Writer {
			return refuse(fmt.Sprintf("full documents from release %q, while the writer is %q; queue the jobs instead", from.release, state.Writer))
		}
		if op.index != "jobs" && (live(op.index) || op.index == "jobs_rebuild") {
			return refuse("direct writes to " + op.index + " cannot be replayed on the standby")
		}
	case "patch", "delete", "edit":
		if op.index != "jobs" && (live(op.index) || op.index == "jobs_rebuild") {
			return refuse("direct writes to " + op.index + " cannot be replayed on the standby")
		}
	case "purge":
		return refuse("a filtered purge cannot be replayed on the standby")
	case "swap", "publish":
		if op.swapped == "jobs" {
			return refuse("a full jobs rebuild would not reach the standby")
		}
	case "position":
		if op.index != "jobs" {
			return refuse("a full jobs rebuild would not reach the standby")
		}
	default:
		return refuse("unknown operation")
	}
	return nil
}

// allowStandby decides a write addressed to a standby release, which its builder
// and follower use. fenced means the sender supplied a fence token.
func allowStandby(state rollout.State, release string, target rollout.Target, op operation, fenced bool) error {
	switch {
	case release == state.Writer:
		return fmt.Errorf("release %q is the writer: use the default route", release)
	case !state.Active() || !target.Capture:
		return fmt.Errorf("release %q is not registered as a standby", release)
	case state.Phase == rollout.Promoting && (op.kind == "create" || op.kind == "swap" || op.kind == "publish"):
		// The follower still needs to apply changes and attest its boundary.
		return errors.New("SearchDB ownership is changing; retry the standby build")
	}
	switch op.kind {
	case "create", "settings":
		return nil
	case "drop":
		if !live(op.index) {
			return nil
		}
	case "replace", "merge", "patch", "delete", "edit":
		if !live(op.index) || op.index == "jobs" && fenced {
			return nil
		}
	case "swap", "publish":
		return nil
	case "position":
		if op.index == "jobs_rebuild" || fenced {
			return nil
		}
	}
	return fmt.Errorf("unsupported standby operation %s on %s", op.kind, op.index)
}

// queries returns the queries of a multi-search, by the exact keys the engine
// reads: a struct would take "IndexUid" for "indexUid".
func queries(body []byte) []map[string]any {
	var payload map[string]any
	if decodeJSON(body, &payload) != nil {
		return nil
	}
	list, _ := payload["queries"].([]any)
	out := make([]map[string]any, 0, len(list))
	for _, item := range list {
		if query, ok := item.(map[string]any); ok {
			out = append(out, query)
		}
	}
	return out
}

// readIndexes returns the live collections a user read covers, or nil for a
// control read that always goes to the writer.
func readIndexes(method, path string, body []byte) []string {
	if method != "POST" {
		return nil
	}
	if path == "/multi-search" {
		var indexes []string
		for _, q := range queries(body) {
			index, _ := q["indexUid"].(string)
			if !live(index) {
				return nil
			}
			if !slices.Contains(indexes, index) {
				indexes = append(indexes, index)
			}
		}
		return indexes
	}
	rest, ok := strings.CutPrefix(path, "/indexes/")
	if !ok {
		return nil
	}
	index, action, _ := strings.Cut(rest, "/")
	if live(index) && (action == "search" || action == "documents/fetch") {
		return []string{index}
	}
	return nil
}

func decodeJSON(body []byte, out any) error {
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	return dec.Decode(out)
}

// paging keys do not change which release answers, so every page of one search
// and its facets come from the same engine.
var paging = []string{"offset", "limit", "page", "hitsPerPage"}

// cohort buckets a read by the identity of its query into 0..99.
func cohort(path string, body []byte) uint32 {
	var value any
	if decodeJSON(body, &value) == nil {
		normalise(value)
		if canonical, err := json.Marshal(value); err == nil {
			body = canonical
		}
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(path))
	_, _ = h.Write(body)
	return h.Sum32() % 100
}

// normalise drops paging and sorts filters, whose group order the Go client
// draws from a map.
func normalise(value any) {
	switch v := value.(type) {
	case map[string]any:
		for _, key := range paging {
			delete(v, key)
		}
		for key, item := range v {
			if key == "filter" {
				v[key] = sortedFilter(item)
				continue
			}
			normalise(item)
		}
	case []any:
		for _, item := range v {
			normalise(item)
		}
	}
}

func sortedFilter(filter any) any {
	groups, ok := filter.([]any)
	if !ok {
		return filter
	}
	out := make([]any, len(groups))
	for i, group := range groups {
		out[i] = sortedFilter(group)
	}
	slices.SortFunc(out, func(a, b any) int {
		x, _ := json.Marshal(a)
		y, _ := json.Marshal(b)
		return bytes.Compare(x, y)
	})
	return out
}

// exclude rewrites a read so the engine cannot return jobs whose removal it has
// not applied yet. Counts and facets exclude them too.
func exclude(path string, body []byte, ids []int64) ([]byte, error) {
	if len(ids) == 0 {
		return body, nil
	}
	list := make([]string, len(ids))
	for i, id := range ids {
		list[i] = strconv.FormatInt(id, 10)
	}
	test := "id NOT IN [" + strings.Join(list, ",") + "]"
	var payload map[string]any
	if err := decodeJSON(body, &payload); err != nil {
		return nil, fmt.Errorf("read payload: %w", err)
	}
	if payload == nil {
		return nil, errors.New("read payload: not an object")
	}
	add := func(q map[string]any) error {
		switch filter := q["filter"].(type) {
		case nil:
			q["filter"] = test
		case string:
			if strings.TrimSpace(filter) == "" {
				q["filter"] = test
			} else {
				q["filter"] = []any{filter, test}
			}
		case []any:
			q["filter"] = append(slices.Clone(filter), test)
		default:
			return errors.New("unexpected filter shape")
		}
		return nil
	}
	objects := func(value any) ([]map[string]any, error) {
		list, ok := value.([]any)
		if !ok {
			return nil, errors.New("unexpected request shape")
		}
		out := make([]map[string]any, len(list))
		for i, item := range list {
			if out[i], ok = item.(map[string]any); !ok {
				return nil, errors.New("unexpected request shape")
			}
		}
		return out, nil
	}
	switch path {
	case "/multi-search":
		queries, err := objects(payload["queries"])
		if err != nil {
			return nil, err
		}
		for _, q := range queries {
			if jobsIndex(q["indexUid"]) {
				if err := add(q); err != nil {
					return nil, err
				}
			}
		}
	case "/grouped":
		facets, err := objects(payload["facets"])
		if err != nil {
			return nil, err
		}
		for _, q := range append(facets, payload) {
			if err := add(q); err != nil {
				return nil, err
			}
		}
	default:
		if err := add(payload); err != nil {
			return nil, err
		}
	}
	return json.Marshal(payload)
}

// fetchesAny reports a documents/fetch that may return one of ids: it names one,
// or lists without naming any. A filter is not added to fetches.
func fetchesAny(body []byte, ids []int64) bool {
	if len(ids) == 0 {
		return false
	}
	var fetch map[string]any
	if decodeJSON(body, &fetch) != nil {
		return true
	}
	asked, err := jobIDs(fetch["ids"])
	return err != nil || len(asked) == 0 ||
		slices.ContainsFunc(asked, func(id int64) bool { return slices.Contains(ids, id) })
}
