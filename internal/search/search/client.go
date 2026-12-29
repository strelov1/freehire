// Package search provides Meilisearch-backed full-text and faceted keyword search
// over jobs: the document shape, the index configuration and read/write helpers. The
// index carries userProvided skill vectors for the match sort; TEI description vectors
// (embed.go) stay in Postgres (job_semantic_chunks) and never reach Meilisearch.
package search

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"github.com/meilisearch/meilisearch-go"
	"github.com/strelov1/freehire/internal/dict/skillvec"
	"github.com/strelov1/freehire/internal/platform/json"
)

const (
	// facetIndexUID is the production index: keyword search, facets, and the `userProvided`
	// skill embedder behind the match sort.
	facetIndexUID = "jobs"
	// facetRebuildUID is the index a full rebuild streams into before swapping over the
	// live one (see Rebuild).
	facetRebuildUID = "jobs_rebuild"
	primaryKey      = "id"
	// embedderModel identifies the embedding model and passage shape, stored beside a job's
	// vector. Changing it marks vectors stale, so EnqueuePendingSemanticJobs re-embeds the
	// catalogue; bump it on a passage-shape change even when the model is the same.
	// Embedding runs on a self-hosted TEI service (not in-engine, not OpenAI) over its native
	// /embed route (embedderURL), which keeps it off Meilisearch's task queue.
	embedderModel = "intfloat/multilingual-e5-base-chunked-v1"
	// embedderURL is the default TEI /embed endpoint (loopback on the production host).
	// WithEmbedURL overrides it, but the backend must serve the same e5 model.
	embedderURL = "http://127.0.0.1:8090/embed"

	// maxTotalHits caps the counted results; below it estimatedTotalHits is the true filtered
	// total. Keep it well above the open-job catalogue or every count saturates at it. Deep
	// paging is bounded separately by maxPageWindow in the handler.
	maxTotalHits = 10000000

	// maxValuesPerFacet raises Meili's per-facet cap of 100. A cap below a facet's value count
	// silently drops values, so keep generous headroom.
	maxValuesPerFacet = 1200

	taskPollInterval = 50 * time.Millisecond
)

// rawClient serves raw Meilisearch calls that bypass the SDK (swap-indexes).
// http.DefaultClient has no timeout, so a hung engine would block a reindex.
var rawClient = &http.Client{Timeout: 30 * time.Second, Transport: rolloutTransport{http.DefaultTransport}}

// Client wraps the Meilisearch service scoped to the facet job index. url/key are kept
// for the raw swap-indexes call the SDK cannot make (see swapIndexes).
type Client struct {
	confirmWrites bool
	manager       meilisearch.ServiceManager
	native        *nativeClient
	facet         meilisearch.IndexManager
	url           string
	key           string
	// embedURL is the TEI /embed endpoint for jobs and CVs. Defaults to embedderURL; it must
	// serve the same e5 model.
	embedURL string
	// embedKey is the optional bearer token for embedURL (WithEmbedAPIKey).
	embedKey string
	// embedConcurrency is how many embed calls a batch runs in flight (default 1). Only a
	// remote GPU endpoint gains from more.
	embedConcurrency int
	// router sends facet requests without query text to a second engine; nil means
	// Meilisearch only (WithFacetEngine).
	router     *facetRouter
	skillWidth atomic.Pointer[liveSkillWidth]
}

// Option customizes a Client at construction (see NewClient).
type Option func(*Client)

// WithEmbedURL points embedding at another TEI-compatible /embed endpoint serving the
// same e5 model. An empty url keeps the default.
func WithEmbedURL(url string) Option {
	return func(c *Client) {
		if url != "" {
			c.embedURL = url
		}
	}
}

// WithEmbedAPIKey sets the bearer token for the embedding endpoint; empty means none.
func WithEmbedAPIKey(key string) Option {
	return func(c *Client) { c.embedKey = key }
}

// WithEmbedConcurrency sets how many embed calls a batch runs in flight (default 1;
// remote GPU endpoints gain from more). A value below 1 keeps the default.
func WithEmbedConcurrency(n int) Option {
	return func(c *Client) {
		if n > 0 {
			c.embedConcurrency = n
		}
	}
}

// NewClient connects to Meilisearch at url with key; no I/O happens until the first
// request. Embedding defaults to embedderURL with no auth and concurrency 1; the
// WithEmbed* options override it. With FREEHIRE_SEARCHDB=1 and FREEHIRE_NATIVE_ADDR
// set, searches use the binary listener. Index management and writes stay on HTTP.
func NewClient(url, key string, opts ...Option) *Client {
	return newClient(url, key, false, opts...)
}

// newConfirmedWriter is an HTTP-only jobs writer for the dual-write drain.
func newConfirmedWriter(url, key string) *Client {
	return newClient(url, key, true)
}

func newClient(url, key string, confirm bool, opts ...Option) *Client {
	// The SDK would ask for //indexes, which no engine serves.
	url = strings.TrimRight(url, "/")
	httpClient := newEngineHTTPClient()
	httpClient.Transport = rolloutTransport{httpClient.Transport}
	if confirm || SearchDBEnabled() {
		// Never take the key or a wave of documents to an address the operator did not name.
		httpClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	}
	// Keep retries in idempotentRetryTransport, which retries bodyless requests.
	// A failed POST surfaces its status for the caller to retry or requeue.
	m := meilisearch.New(url, meilisearch.WithAPIKey(key), meilisearch.WithCustomClient(httpClient), meilisearch.DisableRetries(),
		meilisearch.WithCustomJsonMarshaler(json.Marshal), meilisearch.WithCustomJsonUnmarshaler(json.Unmarshal))
	c := &Client{
		manager:          m,
		confirmWrites:    confirm,
		facet:            m.Index(facetIndexUID),
		url:              url,
		key:              key,
		embedURL:         embedderURL,
		embedConcurrency: 1,
	}
	if !confirm {
		c.native = newNativeClient(key)
	}
	for _, opt := range opts {
		opt(c)
	}
	return c
}

// WithJobsIndex points job writes and single-index reads at another index with
// the same shape. A federated (OR) query still names the live one.
func WithJobsIndex(uid string) Option {
	return func(c *Client) {
		c.facet = c.manager.Index(uid)
		c.native = nil // the native listener reads only the live index
	}
}

// EnsureIndex creates the jobs index and applies its settings, including the skill
// embedder. Idempotent.
func (c *Client) EnsureIndex(ctx context.Context) error {
	// ensure clears inherited embedders first, so the live set is exactly what
	// facetSettings declares.
	return c.ensure(ctx, c.facet, facetIndexUID, primaryKey, facetSettings())
}

// ensure creates the named index (keyed by pk) if absent and applies its settings.
// Shared by the jobs and companies indexes.
func (c *Client) ensure(ctx context.Context, idx meilisearch.IndexManager, uid, pk string, settings *meilisearch.Settings) error {
	if err := c.createIndex(ctx, idx, uid, pk); err != nil {
		return err
	}
	// Reset embedders BEFORE applying settings, never after. Meilisearch merges `embedders`
	// by key, so an index that once had a model-backed embedder would keep embedding every
	// document without the reset, while a reset afterwards deletes the embedder the settings
	// just declared.
	reset, err := idx.ResetEmbedders(ctx)
	if err != nil {
		return fmt.Errorf("search: reset embedders on %s: %w", uid, err)
	}
	// Queue settings without awaiting the reset: the per-index task queue is serial, so
	// submission order is execution order, and awaiting would leave the index embedder-less
	// for a round trip (a match-sort query then 400s). All task ids are awaited below.
	st, err := idx.UpdateSettings(ctx, settings)
	if err != nil {
		return fmt.Errorf("search: update settings: %w", err)
	}
	// facetSearch goes on its own: the SDK tags it omitempty, so false never goes out, and a
	// fresh index defaults to true. Nothing uses /facet-search, and while on, Meili rebuilds
	// its data on every write.
	fs, err := idx.UpdateFacetSearch(ctx, settings.FacetSearch)
	if err != nil {
		return fmt.Errorf("search: update facet search on %s: %w", uid, err)
	}
	return errors.Join(
		c.awaitIndexTask(ctx, idx, reset.TaskUID, uid),
		c.awaitIndexTask(ctx, idx, st.TaskUID, uid),
		c.awaitIndexTask(ctx, idx, fs.TaskUID, uid),
	)
}

// createIndex creates the index (keyed by pk) if absent. An already-existing index is
// the idempotent happy path, not a failure.
func (c *Client) createIndex(ctx context.Context, idx meilisearch.IndexManager, uid, pk string) error {
	create, err := c.manager.CreateIndex(ctx, &meilisearch.IndexConfig{
		Uid:        uid,
		PrimaryKey: pk,
	})
	if err != nil {
		return fmt.Errorf("search: create index: %w", err)
	}
	created, err := idx.WaitForTask(ctx, create.TaskUID, taskPollInterval)
	if err != nil {
		return fmt.Errorf("search: await create index: %w", err)
	}
	if c.confirmWrites && !indexReceipt(created, create.TaskUID, uid, "index_already_exists") {
		return fmt.Errorf("search: creation of %s not confirmed", uid)
	}
	if created.Status == meilisearch.TaskStatusFailed && created.Error.Code != "index_already_exists" {
		return fmt.Errorf("search: create index failed: %s", created.Error.Message)
	}
	return nil
}

// dropIndex deletes an index, tolerating one that does not exist (idempotent), so
// it is safe to clear a leftover rebuild index from an aborted prior run.
func (c *Client) dropIndex(ctx context.Context, uid string) error {
	task, err := c.manager.DeleteIndex(ctx, uid)
	if err != nil {
		return fmt.Errorf("search: delete index %s: %w", uid, err)
	}
	t, err := c.manager.WaitForTask(ctx, task.TaskUID, taskPollInterval)
	if err != nil {
		return fmt.Errorf("search: await delete index %s: %w", uid, err)
	}
	if c.confirmWrites && !indexReceipt(t, task.TaskUID, uid, "index_not_found") {
		return fmt.Errorf("search: deletion of %s not confirmed", uid)
	}
	if t.Status == meilisearch.TaskStatusFailed && t.Error.Code != "index_not_found" {
		return fmt.Errorf("search: delete index %s failed: %s", uid, t.Error.Message)
	}
	return nil
}

// IndexJobs is Async.IndexJobs with the wait.
func (c *Client) IndexJobs(ctx context.Context, docs []JobDocument) error {
	a := c.Async()
	return a.settle(ctx, a.IndexJobs(ctx, docs))
}

type liveSkillWidth struct {
	dimensions int
	expires    time.Time
}

func (c *Client) liveSkillDimensions(ctx context.Context, cached bool) (int, error) {
	if width := c.skillWidth.Load(); cached && width != nil && time.Now().Before(width.expires) {
		return width.dimensions, nil
	}
	embedders, err := c.facet.GetEmbedders(ctx)
	if err != nil {
		return 0, fmt.Errorf("search: read skill embedder: %w", err)
	}
	dimensions := embedders[SkillEmbedder].Dimensions
	if dimensions != skillvec.LegacyDimensions && dimensions != skillvec.Dimensions {
		return 0, fmt.Errorf("search: unsupported live skill vector width %d", dimensions)
	}
	c.skillWidth.Store(&liveSkillWidth{dimensions: dimensions, expires: time.Now().Add(time.Minute)})
	return dimensions, nil
}

func (c *Client) liveJobVectors(ctx context.Context, docs []JobDocument) ([]JobDocument, error) {
	for _, doc := range docs {
		if len(doc.Vectors.Skills) == 0 {
			continue
		}
		width, err := c.liveSkillDimensions(ctx, false)
		if err != nil || width != skillvec.LegacyDimensions {
			return docs, err
		}
		legacy := append([]JobDocument(nil), docs...)
		for i := range legacy {
			if len(legacy[i].Vectors.Skills) > 0 {
				legacy[i].Vectors.Skills = skillvec.LegacyJobVector(legacy[i].Skills)
			}
		}
		return legacy, nil
	}
	return docs, nil
}

// maxPushBytes keeps one documents request under Meilisearch's http_payload_size_limit
// (100 MB default).
var maxPushBytes = 64 << 20 // a var only so a test can force a split

// ndjsonParts encodes docs as NDJSON bodies of at most limit bytes each. A document
// larger than limit on its own still gets a body of its own.
func ndjsonParts(docs []JobDocument, limit int) ([][]byte, error) {
	var parts [][]byte
	var cur []byte
	for _, d := range docs {
		line, err := json.Marshal(d)
		if err != nil {
			return nil, fmt.Errorf("search: encode document %d: %w", d.ID, err)
		}
		if len(cur) > 0 && len(cur)+len(line)+1 > limit {
			parts = append(parts, cur)
			cur = nil
		}
		cur = append(append(cur, line...), '\n')
	}
	if len(cur) > 0 {
		parts = append(parts, cur)
	}
	return parts, nil
}

// SubmitJobs replaces complete documents in the live index without awaiting the task, so
// the ingest indexer never blocks the crawl on Meilisearch. Only the submission error is
// returned; a task failing server-side is reconciled by the batch reindex.
func (c *Client) SubmitJobs(ctx context.Context, docs []JobDocument) error {
	if len(docs) == 0 {
		return nil
	}
	docs, err := c.liveJobVectors(ctx, docs)
	if err != nil {
		return err
	}
	pk := primaryKey
	if _, err := c.facet.AddDocuments(ctx, docs, &meilisearch.DocumentOptions{PrimaryKey: &pk}); err != nil {
		return fmt.Errorf("search: submit documents: %w", err)
	}
	return nil
}

// DeleteJobs is Async.DeleteJobs with the wait.
func (c *Client) DeleteJobs(ctx context.Context, ids []int64) error {
	a := c.Async()
	return a.settle(ctx, a.DeleteJobs(ctx, ids))
}

// SearchParams is a backend-agnostic search request. Filter is the value built
// by Filter (nil for none).
type SearchParams struct {
	// LiteralQuery treats stored text as words, without the user-query DSL or
	// Meilisearch's phrase/exclusion syntax. Similar jobs pass an employer's title.
	LiteralQuery bool
	Query        string
	Filter       any
	Sort         []string
	Limit        int
	Offset       int
	// Vector ranks results by cosine against it using SkillEmbedder instead of text
	// relevance (the match sort); it composes with Filter in one query.
	// Sort must be empty with it: an explicit sort silently overrides vector ranking.
	Vector []float32
	// QFields restricts Query matching to these searchable attributes (see
	// QFieldsFromValues). Nil means Meilisearch's default: all of them.
	QFields []string
	// Prefix lets the last word of Query match as a word prefix, for a query still being
	// typed. Off, the last word is read as complete, which is cheaper (see wholeWords).
	Prefix bool
	// AllWords returns only documents that hold every word of Query. Off, Meilisearch goes on
	// to documents that lack the last words once the full matches run out, which suits a page
	// read from the top but not a list of new postings.
	AllWords bool
	// Attributes names the document fields each hit carries. Nil means all of them.
	Attributes []string
}

// SearchResult holds the matched documents and Meilisearch's estimated total.
type SearchResult struct {
	Hits  []JobDocument
	Total int64
	// TotalIsLowerBound marks a Total that is "at least this many" rather than an estimate
	// of the whole match. Search never sets it; a caller that filters the ranking itself
	// and stops early does (the handler's min_skill_match scan).
	TotalIsLowerBound bool
}

// ErrBadQuery marks a request Meilisearch rejected as malformed (400, e.g. an unparseable
// filter value from client input). A client mistake, not an engine fault: handlers map it
// to 400 without reporting it (see handler.classify). Match with errors.Is.
var ErrBadQuery = errors.New("bad query")

// ErrBusy marks a query Meilisearch turned away because its search queue was full (503,
// "Too many search requests running at the same time") or timed it out in that queue (408,
// with an empty body): the engine is overloaded or briefly stalled, e.g. while an index
// compaction or the last batches of a full rebuild finish. Handlers answer 503 with
// Retry-After and do not report it as a fault (see handler.classify). Match with errors.Is.
var ErrBusy = errors.New("search engine busy")

// BusyRetryAfter is how long Meilisearch asks a turned-away caller to wait.
const BusyRetryAfter = 10 * time.Second

func isBusy(err error) bool {
	var me *meilisearch.Error
	return errors.As(err, &me) &&
		(me.StatusCode == http.StatusServiceUnavailable || me.StatusCode == http.StatusRequestTimeout)
}

// IsUnavailable reports whether err says the engine could not be reached or could not answer
// (connection refused, a timeout, exhausted retries, a 502/503/504 from a proxy or an
// overloaded engine, or a 408 for a request cut short) rather than that it rejected the
// request. Such a failure is not the fault of the documents in the call, so a queue worker
// must not charge them an attempt for it. A per-document rejection ("task N failed", any
// other 4xx) is not unavailability.
func IsUnavailable(err error) bool {
	var me *meilisearch.Error
	if !errors.As(err, &me) {
		// The SDK does not wrap the error of a reply cut short, whose status is lost.
		return errors.Is(err, io.ErrUnexpectedEOF)
	}
	if me.ErrCode == meilisearch.CommunicationError || me.ErrCode == meilisearch.TimeoutError ||
		me.ErrCode == meilisearch.MaxRetriesExceeded {
		return true
	}
	switch me.StatusCode {
	case http.StatusRequestTimeout, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	}
	return false
}

// isBadRequest reports whether err is a Meilisearch API rejection with a 400
// status — the engine refusing a malformed query or filter — as opposed to a
// transport/engine failure. Such rejections are caused by the request itself.
func isBadRequest(err error) bool {
	var me *meilisearch.Error
	return errors.As(err, &me) && me.StatusCode == http.StatusBadRequest
}

// queryErr reports a query failure under the caller's op prefix. Cancellation and
// deadlines take priority over engine errors so a disconnected client does not
// read as a fault. A 400 is tagged ErrBadQuery and a 503 or 408 ErrBusy.
// A free function because disjunctiveFacetCounts is one and has no client in scope.
func queryErr(ctx context.Context, op string, err error) error {
	if ctxErr := ctx.Err(); ctxErr != nil {
		return fmt.Errorf("%s: %w", op, ctxErr)
	}
	if isBadRequest(err) {
		return fmt.Errorf("%s: %w: %v", op, ErrBadQuery, err)
	}
	if isBusy(err) {
		return fmt.Errorf("%s: %w: %w", op, ErrBusy, err)
	}
	return fmt.Errorf("%s: %w", op, err)
}

// buildSearchRequest translates SearchParams into the SDK request. Split out so the
// vector/embedder pairing is testable: a Vector without an embedder name is a 400.
func buildSearchRequest(p SearchParams) *meilisearch.SearchRequest {
	req := &meilisearch.SearchRequest{
		Filter:               p.Filter,
		Sort:                 p.Sort,
		Limit:                int64(p.Limit),
		Offset:               int64(p.Offset),
		AttributesToSearchOn: p.QFields,
		AttributesToRetrieve: p.Attributes,
	}
	if p.AllWords {
		req.MatchingStrategy = meilisearch.All
	}
	if len(p.Vector) > 0 {
		req.Vector = p.Vector
		// SemanticRatio 1 is pure vector ranking; less blends in keyword score, which is noise
		// for this sort's empty query.
		req.Hybrid = &meilisearch.SearchRequestHybrid{Embedder: SkillEmbedder, SemanticRatio: 1}
	}
	return req
}

// Search runs a query against the jobs (facet/keyword) index and decodes the hits.
func (c *Client) Search(ctx context.Context, p SearchParams) (SearchResult, error) {
	if len(p.Vector) != skillvec.Dimensions {
		return c.searchJobs(ctx, p)
	}
	width, err := c.liveSkillDimensions(ctx, true)
	if err != nil {
		return SearchResult{}, err
	}
	result, err := c.searchWithSkillWidth(ctx, p, width)
	if !errors.Is(err, ErrBadQuery) {
		return result, err
	}
	// A cached width can be stale immediately after a swap.
	if next, readErr := c.liveSkillDimensions(ctx, false); readErr == nil && next != width {
		return c.searchWithSkillWidth(ctx, p, next)
	}
	return result, err
}

func (c *Client) searchWithSkillWidth(ctx context.Context, p SearchParams, width int) (SearchResult, error) {
	if width == skillvec.LegacyDimensions {
		p.Vector = skillvec.LegacyProfileVector(p.Vector)
		if len(p.Vector) == 0 {
			return SearchResult{}, nil
		}
	}
	return c.searchJobs(ctx, p)
}

func (c *Client) searchJobs(ctx context.Context, p SearchParams) (SearchResult, error) {
	p.Filter = withOpenJobs(p.Filter)
	alts := []Alternative{{Text: literalSearchText(p.Query)}}
	if !p.LiteralQuery {
		var err error
		alts, err = parseJobQuery(p.Query, p.Prefix)
		if err != nil {
			return SearchResult{}, err
		}
	}
	if !p.Prefix {
		for i := range alts {
			alts[i].Text = wholeWords(alts[i].Text)
		}
	}
	var (
		hits  meilisearch.Hits
		total int64
	)
	if len(alts) == 1 {
		p.Query = alts[0].Text
		if alts[0].Fields != nil {
			p.QFields = alts[0].Fields
		}
		req := buildSearchRequest(p)
		if c.native != nil {
			req.Query = p.Query
			return c.native.jobHits(ctx, nativeJobs, req)
		}
		resp, err := c.facet.Search(ctx, p.Query, req)
		if err != nil {
			return SearchResult{}, queryErr(ctx, "search: query", err)
		}
		hits, total = resp.Hits, resp.EstimatedTotalHits
	} else {
		req := buildFederatedSearch(p, alts)
		if c.native != nil {
			return c.native.jobHits(ctx, nativeMulti, req)
		}
		resp, err := c.manager.MultiSearch(ctx, req)
		if err != nil {
			return SearchResult{}, queryErr(ctx, "search: federated query", err)
		}
		hits, total = resp.Hits, resp.EstimatedTotalHits
	}

	var docs []JobDocument
	if err := hits.DecodeInto(&docs); err != nil {
		return SearchResult{}, fmt.Errorf("search: decode hits: %w", err)
	}
	return SearchResult{Hits: docs, Total: total}, nil
}

// CurrentEmbedderModel is the identity of the embedder currently embedding jobs.
// Persisted alongside a CV vector so a model change marks the vector stale.
func CurrentEmbedderModel() string { return embedderModel }

// awaitTask blocks until a Meilisearch task settles and reports a failed task as
// an error.
func (c *Client) awaitTask(ctx context.Context, idx meilisearch.IndexManager, taskUID int64) error {
	return c.awaitIndexTask(ctx, idx, taskUID, facetIndexUID)
}

func (c *Client) awaitIndexTask(ctx context.Context, idx meilisearch.IndexManager, taskUID int64, index string) error {
	t, err := idx.WaitForTask(ctx, taskUID, taskPollInterval)
	if c.confirmWrites && (err != nil || t == nil || taskUID <= 0 || t.UID != taskUID || t.IndexUID != index || t.Status != meilisearch.TaskStatusSucceeded) {
		// Preserve the run budget signal without logging the engine response.
		if ctx.Err() != nil && errors.Is(err, ctx.Err()) {
			return fmt.Errorf("search: %s task %d not confirmed: %w", index, taskUID, ctx.Err())
		}
		return fmt.Errorf("search: %s task %d not confirmed", index, taskUID)
	}
	if err != nil {
		return fmt.Errorf("search: await task %d: %w", taskUID, err)
	}
	if t.Status == meilisearch.TaskStatusFailed {
		return fmt.Errorf("search: task %d failed: %s", taskUID, t.Error.Message)
	}
	return nil
}

// awaitManagerTask waits for an engine-level task (one not scoped to a single
// index, e.g. swap-indexes) by polling the global task endpoint.
func (c *Client) awaitManagerTask(ctx context.Context, taskUID int64) error {
	t, err := c.manager.WaitForTask(ctx, taskUID, taskPollInterval)
	if c.confirmWrites && (taskUID <= 0 || err != nil || t == nil || t.UID != taskUID || t.Status != meilisearch.TaskStatusSucceeded) {
		return fmt.Errorf("search: swap task %d not confirmed", taskUID)
	}
	if err != nil {
		return fmt.Errorf("search: await task %d: %w", taskUID, err)
	}
	if t.Status == meilisearch.TaskStatusFailed {
		return fmt.Errorf("search: task %d failed: %s", taskUID, t.Error.Message)
	}
	return nil
}
