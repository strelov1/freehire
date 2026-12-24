//go:build integration

package handler

import (
	"context"
	"fmt"
	"io"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"

	"github.com/strelov1/freehire/internal/platform/db"
)

// TestJobCopies_ExactShape pins the wire form the contract must keep: an always-present
// posted_at (null when unknown), the apply URL, and meta carrying only the total.
func TestJobCopies_ExactShape(t *testing.T) {
	pool := startPostgres(t)
	q := db.New(pool)
	truncateApplyFormJobs(t, pool)
	seedApplyFormJob(t, q, "acme:1", "staff-engineer-acme-1")

	app := fiber.New(fiber.Config{ErrorHandler: RenderError})
	mountJobsContract(app, &jobsHandlers{queries: q}, middleware{})
	resp, err := app.Test(httptest.NewRequestWithContext(context.Background(), fiber.MethodGet, "/api/v1/jobs/staff-engineer-acme-1/copies", nil))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	body := string(raw)
	want := `{"data":[{"public_slug":"staff-engineer-acme-1","location":"Remote","apply_url":"https://freehire.me/api/v1/go/staff-engineer-acme-1?src=web","posted_at":null}],"meta":{"total":1}}`
	if resp.StatusCode != fiber.StatusOK || body != want {
		t.Fatalf("status %d, body %s\nwant %s", resp.StatusCode, body, want)
	}
}

// A retail employer folds thousands of per-store postings under one canon, and walking them all
// ran the request into the statement timeout. Past the cap the answer says it is partial: the
// total is what was walked, marked as a lower bound, in the same meta envelope.
func TestJobCopies_AHugeGroupReportsALowerBound(t *testing.T) {
	pool := startPostgres(t)
	q := db.New(pool)
	truncateApplyFormJobs(t, pool)
	canon := seedApplyFormJob(t, q, "acme:canon", "staff-engineer-acme-canon")
	for i := range 1000 {
		seedApplyFormJob(t, q, fmt.Sprintf("acme:%d", i), fmt.Sprintf("staff-engineer-acme-%d", i))
	}
	if _, err := pool.Exec(context.Background(),
		"UPDATE jobs SET duplicate_of_role = $1 WHERE id <> $1", canon); err != nil {
		t.Fatalf("fold the group: %v", err)
	}

	app := fiber.New(fiber.Config{ErrorHandler: RenderError})
	mountJobsContract(app, &jobsHandlers{queries: q}, middleware{})
	resp, err := app.Test(httptest.NewRequestWithContext(context.Background(), fiber.MethodGet,
		"/api/v1/jobs/staff-engineer-acme-canon/copies?limit=1", nil), -1)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	want := `"meta":{"total":1000,"total_capped":true}}`
	if resp.StatusCode != fiber.StatusOK || !strings.HasSuffix(string(raw), want) {
		t.Fatalf("status %d, body %s\nwant it to end with %s", resp.StatusCode, raw, want)
	}
}
