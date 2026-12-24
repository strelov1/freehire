package main

import (
	"context"
	"errors"
	"net/http"

	"testing"

	"golang.org/x/net/html"

	"github.com/strelov1/freehire/internal/ingest/sources"
)

// erroringClient answers every verb with a canned error, standing in for a platform that
// refuses or a host that never answers.
type erroringClient struct{ err error }

func (c erroringClient) GetJSON(context.Context, string, any) error       { return c.err }
func (c erroringClient) PostJSON(context.Context, string, any, any) error { return c.err }
func (c erroringClient) GetXML(context.Context, string, any) error        { return c.err }
func (c erroringClient) GetHTML(context.Context, string) (*html.Node, error) {
	return nil, c.err
}
func (c erroringClient) GetText(context.Context, string) (string, error) { return "", c.err }
func (c erroringClient) GetJSONWithHeaders(context.Context, string, map[string]string, any) error {
	return c.err
}
func (c erroringClient) PostJSONWithHeaders(context.Context, string, map[string]string, any, any) error {
	return c.err
}

// A prober turns every transport failure into "no such board" — right for a dead host,
// wrong for a refusal. The counting client is the only place that still sees the
// difference, so it has to separate them.
func TestCountingClientSeparatesRefusalsFromOtherFailures(t *testing.T) {
	refused := newCountingClient(erroringClient{
		err: &sources.StatusError{Method: http.MethodGet, Code: http.StatusTooManyRequests, URL: "u"},
	})
	_ = refused.GetJSON(context.Background(), "u", nil)
	if got := refused.refused(); got != 1 {
		t.Errorf("refused = %d, want 1", got)
	}
	if got := refused.answered(); got != 0 {
		t.Errorf("answered = %d, want 0", got)
	}

	dead := newCountingClient(erroringClient{err: errors.New("dial tcp: i/o timeout")})
	_ = dead.GetJSON(context.Background(), "u", nil)
	if got := dead.answered(); got != 0 {
		t.Errorf("dead host answered = %d, want 0", got)
	}
	if got := dead.refused(); got != 0 {
		t.Errorf("a timeout is not a refusal, refused = %d, want 0", got)
	}
}

// A 404 is the platform answering "no such board" — the outcome a harvest is built to read,
// and not a sign anything is wrong with the run.
func TestCountingClientDoesNotCountAbsenceAsRefusal(t *testing.T) {
	c := newCountingClient(erroringClient{
		err: &sources.StatusError{Method: http.MethodGet, Code: http.StatusNotFound, URL: "u"},
	})
	_ = c.GetJSON(context.Background(), "u", nil)
	if got := c.refused(); got != 0 {
		t.Errorf("a 404 is an answer, refused = %d, want 0", got)
	}
}

func TestCountingClientCountsSuccessfulAnswers(t *testing.T) {
	c := newCountingClient(erroringClient{err: nil})
	_ = c.GetJSON(context.Background(), "u", nil)
	_ = c.GetXML(context.Background(), "u", nil)
	if got := c.answered(); got != 2 {
		t.Errorf("answered = %d, want 2", got)
	}
}

// A prober reads postings out of a body cut at the size cap, so the platform did answer.
func TestCountingClientCountsAnOversizedBodyAsAnswered(t *testing.T) {
	c := newCountingClient(erroringClient{err: &sources.BodyTooLargeError{URL: "u", Limit: 1}})
	_, _ = c.GetText(context.Background(), "u")
	if c.answered() != 1 || c.refused() != 0 {
		t.Errorf("answered = %d, refused = %d, want 1 and 0", c.answered(), c.refused())
	}
}

// The whole point: a run the platform mostly refused is not a harvest that found nothing,
// and it must not be reported as one.
func TestRefusalsDominated(t *testing.T) {
	if !refusalsDominated(10, 3) {
		t.Error("more refusals than answers must be reported as a refused run")
	}
	if refusalsDominated(3, 10) {
		t.Error("a few refusals among many answers is normal")
	}
	if refusalsDominated(0, 0) {
		t.Error("a run that made no requests is not a refused run")
	}
}

// A 503 is not a rate limit. Traffit answers an unknown tenant with one — 200 for a live
// board, 503 for a slug nobody owns — so counting it as a refusal turned a completely normal
// run (every candidate simply absent) into "refused=15467, nothing written, exit 1".
func TestCountingClientDoesNotCountServiceUnavailableAsRefusal(t *testing.T) {
	c := newCountingClient(erroringClient{
		err: &sources.StatusError{Method: http.MethodGet, Code: http.StatusServiceUnavailable, URL: "u"},
	})
	_ = c.GetJSON(context.Background(), "u", nil)
	if got := c.refused(); got != 0 {
		t.Errorf("a 503 is ambiguous and must not count as a refusal, refused = %d, want 0", got)
	}
	if got := c.answered(); got != 1 {
		t.Errorf("answered = %d, want 1 — the platform did answer", got)
	}
}

// Discovery answers (Common Crawl, through the same client) must not outvote the platform's
// refusals once probing starts.
func TestCountingClientResetDropsDiscoveryAnswers(t *testing.T) {
	c := newCountingClient(fakeGetter{"https://index.commoncrawl.org/collinfo.json": commonCrawlCollInfoBody})
	for range 5 {
		_, _ = c.GetText(context.Background(), "https://index.commoncrawl.org/collinfo.json")
	}
	c.reset()
	c.record(&sources.StatusError{Method: http.MethodGet, Code: http.StatusTooManyRequests, URL: "u"})
	if c.refused() != 1 || c.answered() != 0 {
		t.Fatalf("after reset: refused=%d answered=%d, want 1/0", c.refused(), c.answered())
	}
	if !refusalsDominated(c.refused(), c.answered()) {
		t.Error("a refused probe after discovery must still dominate")
	}
}

// The run's own discovery step must leave the guard counting probes only: Common Crawl answers by
// the hundred would otherwise outvote a platform that refuses every probe, and the run would exit 0.
func TestRunCandidatesKeepsDiscoveryOutOfRefusalGuard(t *testing.T) {
	const cdx = "https://index.commoncrawl.org/CC-MAIN-2026-30-index?url="
	c := newCountingClient(fakeGetter{
		"https://index.commoncrawl.org/collinfo.json":                                  commonCrawlCollInfoBody,
		cdx + "jobs.smartrecruiters.com/*&output=json&showNumPages=true&pageSize=1":    `{"pages":1}`,
		cdx + "jobs.smartrecruiters.com/*&output=json&page=0&pageSize=1":               `{"url": "https://jobs.smartrecruiters.com/Acme/123"}`,
		cdx + "careers.smartrecruiters.com/*&output=json&showNumPages=true&pageSize=1": `{"pages":1}`,
		cdx + "careers.smartrecruiters.com/*&output=json&page=0&pageSize=1":            `{"url": "https://careers.smartrecruiters.com/Beta"}`,
	})
	raw, _, _, err := runCandidates(context.Background(), "smartrecruiters", probers["smartrecruiters"], c, "")
	if err != nil {
		t.Fatalf("runCandidates: %v", err)
	}
	if len(raw) != 2 {
		t.Fatalf("candidates = %v, want the two discovered boards", raw)
	}
	if c.refused() != 0 || c.answered() != 0 {
		t.Fatalf("after discovery: refused=%d answered=%d, want 0/0", c.refused(), c.answered())
	}
	c.record(&sources.StatusError{Method: http.MethodGet, Code: http.StatusTooManyRequests, URL: "u"})
	if !refusalsDominated(c.refused(), c.answered()) {
		t.Error("one refused probe after more discovery answers must still stop the run")
	}
}
