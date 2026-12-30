package atsapply

import (
	"context"
	"net/http"
	"testing"

	"golang.org/x/net/html"

	"github.com/strelov1/freehire/internal/application/autoapply"
	"github.com/strelov1/freehire/internal/ingest/applyform"
	"github.com/strelov1/freehire/internal/ingest/sources/kit"
)

// fakePages is the board's HTTP side: every page read is answered with err.
type fakePages struct {
	applyform.Transport // a provider with no live fetcher calls neither of the other two
	err                 error
	read                []string
}

func (p *fakePages) GetHTML(_ context.Context, url string) (*html.Node, error) {
	p.read = append(p.read, url)
	return &html.Node{}, p.err
}

// recruiteeClient is wired as cmd/auto-apply wires it: the stored form the crawl wrote, the
// board's pages, and the cloud agent. The agent answers every run with report.
func recruiteeClient(t *testing.T, pages *fakePages, report string) (*Client, *int) {
	t.Helper()
	t.Setenv("AUTO_APPLY_BROWSERUSE_ENFORCE", "1")
	url, runs := newFakeBrowserUseServer(t, report)
	stored := applyform.Form{Provider: "recruitee", Fields: []applyform.Field{
		{ID: "email", Label: "Email", Type: applyform.TypeText, Required: true},
	}}
	c := NewClient(pages, nil, nil, "", nil, nil, nil, nil, nil).
		WithStoredFormReader(&fakeFormReader{found: true, form: stored}).
		WithBrowserUse(newTestBrowserUseExecutor(url))
	return c, runs
}

var recruiteeClaim = autoapply.Claimed{
	Provider: "recruitee", ExternalID: "example:123", JobURL: "https://example.recruitee.com/o/go-engineer",
}

// Recruitee is the one provider whose form is never fetched live, so only its page can say the
// posting is still there. A removed one answers 404, and an agent sent to it can only report
// that the vacancy does not exist, which parks the attempt for good.
func TestSubmit_ARemovedRecruiteePostingIsClosedWithoutARun(t *testing.T) {
	for _, code := range []int{http.StatusNotFound, http.StatusGone} {
		pages := &fakePages{err: &kit.StatusError{Code: code}}
		c, runs := recruiteeClient(t, pages, "PARKED: The vacancy page says it does not exist or has been removed")

		result, err := c.Submit(context.Background(), recruiteeClaim, map[string]string{"email": "ada@example.com"})
		if err != nil {
			t.Fatalf("Submit: %v", err)
		}
		if result.Status != autoapply.StatusJobClosed || result.Reason != autoapply.ReasonJobClosed {
			t.Errorf("status %d: result = %+v, want job_closed/%s", code, result, autoapply.ReasonJobClosed)
		}
		if *runs != 0 {
			t.Errorf("status %d: browser-use runs = %d, want 0", code, *runs)
		}
		if len(pages.read) != 1 || pages.read[0] != recruiteeClaim.JobURL {
			t.Errorf("status %d: pages read = %v, want the posting's own page once", code, pages.read)
		}
	}
}

// Only "not found" is the board's word that the posting is gone. A refusal or an outage says
// nothing about it, and the attempt goes on as before.
func TestSubmit_ARecruiteePageThatCannotBeReadStillGoesToTheAgent(t *testing.T) {
	for name, pageErr := range map[string]error{
		"page answers":  nil,
		"rate limited":  &kit.StatusError{Code: http.StatusTooManyRequests},
		"refused":       &kit.StatusError{Code: http.StatusForbidden},
		"board is down": &kit.StatusError{Code: http.StatusServiceUnavailable},
		"no answer":     context.DeadlineExceeded,
		// A challenge is a refusal whatever status carries it.
		"challenged": &kit.StatusError{Code: http.StatusNotFound, Challenge: true},
	} {
		c, runs := recruiteeClient(t, &fakePages{err: pageErr}, "CONFIRMED: Thanks for applying!")

		result, err := c.Submit(context.Background(), recruiteeClaim, map[string]string{"email": "ada@example.com"})
		if err != nil {
			t.Fatalf("%s: Submit: %v", name, err)
		}
		if result.Status != autoapply.StatusApplied || *runs != 1 {
			t.Errorf("%s: result = %+v after %d runs, want applied after one", name, result, *runs)
		}
	}
}
