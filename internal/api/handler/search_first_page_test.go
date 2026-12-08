package handler

import (
	"context"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"

	"github.com/strelov1/freehire/internal/job/jobview"
	"github.com/strelov1/freehire/internal/search/search"
)

func TestSearchJobs_FirstPageSurvivesBusyIndex(t *testing.T) {
	idx := &fakeSearcher{res: search.SearchResult{
		Hits: []search.JobDocument{
			{ID: 1, Job: jobview.Job{PublicSlug: "first-job"}},
			{ID: 2, Job: jobview.Job{PublicSlug: "second-job"}},
		},
		Total: 2,
	}}
	visible := []int64{1, 2}
	page := &firstSearchPage{visible: func(context.Context, []int64) ([]int64, error) {
		return visible, nil
	}}
	app := searchHandlerApp(&searchHandlers{search: idx, firstPage: page})
	const browse = "/api/v1/jobs/search?limit=20&offset=0"
	status, _ := doGet(t, app, browse)
	if status != fiber.StatusOK {
		t.Fatalf("warm search: status = %d, want 200", status)
	}

	idx.err = search.ErrBusy
	visible = []int64{2}
	current := *page.last.Load()
	current.fetchedAt = time.Now().Add(-2 * firstPageFresh)
	current.refreshAt = current.fetchedAt.Add(firstPageFresh)
	page.last.Store(&current)

	status, body := doGet(t, app, browse)
	if status != fiber.StatusOK {
		t.Fatalf("stale search: status = %d, body = %v", status, body)
	}
	jobs := body["data"].([]any)
	if len(jobs) != 1 || jobs[0].(map[string]any)["public_slug"] != "second-job" {
		t.Fatalf("stale search returned a job no longer visible: %v", jobs)
	}
	status, _ = doGet(t, app, browse+"&q=developer")
	if status != fiber.StatusServiceUnavailable {
		t.Fatalf("filtered search: status = %d, want 503", status)
	}

	current.fetchedAt = time.Now().Add(-2 * firstPageMaxAge)
	current.refreshAt = current.fetchedAt.Add(firstPageFresh)
	page.last.Store(&current)
	status, _ = doGet(t, app, browse)
	if status != fiber.StatusServiceUnavailable {
		t.Fatalf("expired cache: status = %d, want 503", status)
	}
}
