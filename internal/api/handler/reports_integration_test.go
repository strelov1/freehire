//go:build integration

// End-to-end HTTP tests for the job-report endpoints against a real Postgres: file
// (201/409/401/400/404), the role-gated review queue (200/403), resolve (optionally
// soft-closing the job, 200/409), and dismiss (records the reason, leaves the job open).
// Run with: go test -tags=integration ./internal/api/handler/
package handler

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/strelov1/freehire/internal/platform/json"

	"github.com/strelov1/freehire/internal/engage/jobremoval"
	"github.com/strelov1/freehire/internal/engage/report"
	"github.com/strelov1/freehire/internal/identity/auth"
	"github.com/strelov1/freehire/internal/platform/db"
)

func TestReportsEndToEnd(t *testing.T) {
	pool := startPostgres(t)
	ctx := context.Background()

	var modID, user1ID, user2ID int64
	if err := pool.QueryRow(ctx,
		`INSERT INTO users (email, role) VALUES ('mod@example.test', 'moderator') RETURNING id`).Scan(&modID); err != nil {
		t.Fatalf("seed moderator: %v", err)
	}
	if err := pool.QueryRow(ctx,
		`INSERT INTO users (email) VALUES ('u1@example.test') RETURNING id`).Scan(&user1ID); err != nil {
		t.Fatalf("seed user1: %v", err)
	}
	if err := pool.QueryRow(ctx,
		`INSERT INTO users (email) VALUES ('u2@example.test') RETURNING id`).Scan(&user2ID); err != nil {
		t.Fatalf("seed user2: %v", err)
	}

	const slug1, slug2 = "go-dev-acme-aaaa1111", "fe-dev-beta-bbbb2222"
	var job1ID, job2ID int64
	if err := pool.QueryRow(ctx,
		`INSERT INTO jobs (source, external_id, url, title, public_slug)
		 VALUES ('test', 'report-1', 'http://example.test/1', 'Go Dev', $1) RETURNING id`, slug1).Scan(&job1ID); err != nil {
		t.Fatalf("seed job1: %v", err)
	}
	if err := pool.QueryRow(ctx,
		`INSERT INTO jobs (source, external_id, url, title, public_slug)
		 VALUES ('test', 'report-2', 'http://example.test/2', 'Frontend Dev', $1) RETURNING id`, slug2).Scan(&job2ID); err != nil {
		t.Fatalf("seed job2: %v", err)
	}

	iss := auth.NewIssuer("test-secret", time.Hour)
	modCookie, _ := iss.Issue(modID, testTokenVersion)
	user1Cookie, _ := iss.Issue(user1ID, testTokenVersion)
	user2Cookie, _ := iss.Issue(user2ID, testTokenVersion)
	queries := db.New(pool)
	notifier := &recordingNotifier{}
	h := newReportHandlers(queries, jobremoval.New(queries, nil))
	h.report.WithNotifier(notifier)

	app := fiber.New(fiber.Config{ErrorHandler: RenderError})
	keyAuth := auth.RequireAuthOrKey(iss, testVersions, apiKeys{queries})
	requireMod := auth.RequireRole(queries, "moderator")
	h.register(app.Group("/api/v1"), middleware{key: keyAuth, moderator: requireMod},
		newContract(contractHandlers{reportHandlers: h}))

	req := func(method, path, cookie, body string) *http.Request {
		var r *http.Request
		if body != "" {
			r = httptest.NewRequest(method, path, bytes.NewReader([]byte(body)))
			r.Header.Set("Content-Type", "application/json")
		} else {
			r = httptest.NewRequest(method, path, nil)
		}
		if cookie != "" {
			r.AddCookie(&http.Cookie{Name: auth.CookieName, Value: cookie})
		}
		return r
	}
	decodeID := func(t *testing.T, resp *http.Response) int64 {
		t.Helper()
		var out struct {
			Data struct {
				ID int64 `json:"id"`
			} `json:"data"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
			t.Fatalf("decode: %v", err)
		}
		return out.Data.ID
	}

	closedReason := func(t *testing.T, slug string) string {
		t.Helper()
		var reason string
		if err := pool.QueryRow(ctx, "SELECT closed_reason FROM jobs WHERE public_slug = $1 AND closed_at IS NOT NULL", slug).Scan(&reason); err != nil {
			t.Fatalf("%s is not closed: %v", slug, err)
		}
		return reason
	}

	resolve := func(t *testing.T, id int64, body string) {
		t.Helper()
		resp, err := app.Test(req(fiber.MethodPost, "/api/v1/reports/"+itoa(id)+"/resolve", modCookie, body))
		if err != nil {
			t.Fatalf("resolve: %v", err)
		}
		defer func() { _ = resp.Body.Close() }()
		if resp.StatusCode != fiber.StatusOK {
			t.Fatalf("resolve status = %d, want 200", resp.StatusCode)
		}
	}

	const goodReport = `{"reason":"fraud","details":"asks for an upfront payment","contact_telegram":"@reporter"}`
	var report1ID int64

	t.Run("user files a report (201, pending, owned)", func(t *testing.T) {
		resp, err := app.Test(req(fiber.MethodPost, "/api/v1/jobs/"+slug1+"/reports", user1Cookie, goodReport))
		if err != nil {
			t.Fatalf("file: %v", err)
		}
		if resp.StatusCode != fiber.StatusCreated {
			b, _ := io.ReadAll(resp.Body)
			t.Fatalf("status = %d, want 201 (body %s)", resp.StatusCode, b)
		}
		report1ID = decodeID(t, resp)

		var status string
		var reportedBy, jobID int64
		if err := pool.QueryRow(ctx,
			"SELECT status, reported_by, job_id FROM job_reports WHERE id = $1", report1ID).Scan(&status, &reportedBy, &jobID); err != nil {
			t.Fatalf("read back: %v", err)
		}
		if status != "pending" || reportedBy != user1ID || jobID != job1ID {
			t.Errorf("stored = %q/%d/%d, want pending/%d/%d", status, reportedBy, jobID, user1ID, job1ID)
		}
	})

	t.Run("duplicate open report by the same user is a 409", func(t *testing.T) {
		resp, err := app.Test(req(fiber.MethodPost, "/api/v1/jobs/"+slug1+"/reports", user1Cookie, goodReport))
		if err != nil {
			t.Fatalf("dup file: %v", err)
		}
		if resp.StatusCode != fiber.StatusConflict {
			t.Errorf("status = %d, want 409", resp.StatusCode)
		}
	})

	t.Run("a different user reporting the same job is allowed (201)", func(t *testing.T) {
		resp, err := app.Test(req(fiber.MethodPost, "/api/v1/jobs/"+slug1+"/reports", user2Cookie, goodReport))
		if err != nil {
			t.Fatalf("u2 file: %v", err)
		}
		if resp.StatusCode != fiber.StatusCreated {
			t.Errorf("status = %d, want 201", resp.StatusCode)
		}
	})

	t.Run("unauthenticated report is a 401", func(t *testing.T) {
		resp, err := app.Test(req(fiber.MethodPost, "/api/v1/jobs/"+slug1+"/reports", "", goodReport))
		if err != nil {
			t.Fatalf("anon file: %v", err)
		}
		if resp.StatusCode != fiber.StatusUnauthorized {
			t.Errorf("status = %d, want 401", resp.StatusCode)
		}
	})

	t.Run("an out-of-vocabulary reason is 400", func(t *testing.T) {
		resp, err := app.Test(req(fiber.MethodPost, "/api/v1/jobs/"+slug2+"/reports", user1Cookie,
			`{"reason":"because","details":"x"}`))
		if err != nil {
			t.Fatalf("bad file: %v", err)
		}
		if resp.StatusCode != fiber.StatusBadRequest {
			t.Errorf("status = %d, want 400", resp.StatusCode)
		}
	})

	// The reason already says what is wrong; the free text is elaboration, and
	// elaboration is voluntary. Blank is stored as absent rather than refused, so a
	// moderator never meets whitespace typed to get past a required field.
	t.Run("a reason with blank details is accepted and stored empty", func(t *testing.T) {
		// Its own job: filing leaves a PENDING report, and the (user, job) pair is
		// unique per open report — reusing a pair another subtest needs would hand
		// that one a 409 instead of the report it expects.
		const blankSlug = "blank-details-gamma-eeee5555"
		if _, err := pool.Exec(ctx,
			`INSERT INTO jobs (source, external_id, url, title, public_slug)
			 VALUES ('test', 'report-blank', 'http://example.test/3', 'Blank Dev', $1)`, blankSlug); err != nil {
			t.Fatalf("seed job: %v", err)
		}
		resp, err := app.Test(req(fiber.MethodPost, "/api/v1/jobs/"+blankSlug+"/reports", user1Cookie,
			`{"reason":"spam","details":"   "}`))
		if err != nil {
			t.Fatalf("file without details: %v", err)
		}
		if resp.StatusCode != fiber.StatusCreated {
			t.Fatalf("status = %d, want 201", resp.StatusCode)
		}
		id := decodeID(t, resp)
		var details string
		if err := pool.QueryRow(ctx, "SELECT details FROM job_reports WHERE id = $1", id).Scan(&details); err != nil {
			t.Fatalf("read back: %v", err)
		}
		if details != "" {
			t.Errorf("details = %q, want empty", details)
		}
	})

	t.Run("unknown job slug is a 404", func(t *testing.T) {
		resp, err := app.Test(req(fiber.MethodPost, "/api/v1/jobs/does-not-exist/reports", user1Cookie, goodReport))
		if err != nil {
			t.Fatalf("missing slug: %v", err)
		}
		if resp.StatusCode != fiber.StatusNotFound {
			t.Errorf("status = %d, want 404", resp.StatusCode)
		}
	})

	t.Run("non-moderator is forbidden from the queue (403)", func(t *testing.T) {
		resp, err := app.Test(req(fiber.MethodGet, "/api/v1/reports", user1Cookie, ""))
		if err != nil {
			t.Fatalf("queue as user: %v", err)
		}
		if resp.StatusCode != fiber.StatusForbidden {
			t.Errorf("status = %d, want 403", resp.StatusCode)
		}
	})

	t.Run("moderator sees the queue with reporter email and job fields", func(t *testing.T) {
		resp, err := app.Test(req(fiber.MethodGet, "/api/v1/reports", modCookie, ""))
		if err != nil {
			t.Fatalf("queue as mod: %v", err)
		}
		if resp.StatusCode != fiber.StatusOK {
			t.Fatalf("status = %d, want 200", resp.StatusCode)
		}
		var out struct {
			Data []struct {
				ID            int64  `json:"id"`
				ReporterEmail string `json:"reporter_email"`
				JobSlug       string `json:"job_slug"`
				JobTitle      string `json:"job_title"`
				ReportedBy    *int64 `json:"reported_by"`
			} `json:"data"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
			t.Fatalf("decode: %v", err)
		}
		var found bool
		for _, r := range out.Data {
			if r.ReportedBy != nil {
				t.Error("reported_by must not be exposed on the wire")
			}
			if r.ID == report1ID {
				found = true
				if r.ReporterEmail != "u1@example.test" || r.JobSlug != slug1 || r.JobTitle != "Go Dev" {
					t.Errorf("queue row = email %q slug %q title %q", r.ReporterEmail, r.JobSlug, r.JobTitle)
				}
			}
		}
		if !found {
			t.Errorf("pending report %d not in the queue", report1ID)
		}
	})

	t.Run("moderator removes a scam for good (200)", func(t *testing.T) {
		resp, err := app.Test(req(fiber.MethodPost, "/api/v1/reports/"+itoa(report1ID)+"/resolve", modCookie,
			`{"remove_job":true,"note":"Confirmed — the listing is gone","notify_reporter":true}`))
		if err != nil {
			t.Fatalf("resolve: %v", err)
		}
		if resp.StatusCode != fiber.StatusOK {
			b, _ := io.ReadAll(resp.Body)
			t.Fatalf("status = %d, want 200 (body %s)", resp.StatusCode, b)
		}
		var status string
		var reviewedBy int64
		if err := pool.QueryRow(ctx,
			"SELECT status, reviewed_by FROM job_reports WHERE id = $1", report1ID).Scan(&status, &reviewedBy); err != nil {
			t.Fatalf("read report: %v", err)
		}
		if status != "resolved" || reviewedBy != modID {
			t.Errorf("report status/reviewer = %q/%d, want resolved/%d", status, reviewedBy, modID)
		}
		if got := closedReason(t, slug1); got != "employer_deleted" {
			t.Errorf("job1 closed_reason = %q, want it removed for good", got)
		}
		var note string
		if err := pool.QueryRow(ctx, "SELECT review_reason FROM job_reports WHERE id = $1", report1ID).Scan(&note); err != nil {
			t.Fatalf("read note: %v", err)
		}
		if note != "Confirmed — the listing is gone" {
			t.Errorf("stored note = %q, want the moderator's note", note)
		}
		if len(notifier.sent) != 1 {
			t.Fatalf("notices sent = %d, want 1", len(notifier.sent))
		}
		if d := notifier.sent[0]; d.Email != "u1@example.test" || !d.JobClosed || d.Outcome != report.OutcomeResolved || d.JobSlug != "" {
			t.Errorf("notice = %+v, want a resolved/closed notice to u1 with no page to link to", d)
		}
	})

	t.Run("a second report on the removed job has no page to link to", func(t *testing.T) {
		pending, err := queries.ListPendingReports(ctx)
		if err != nil {
			t.Fatalf("queue: %v", err)
		}
		var second int64
		for _, r := range pending {
			if r.JobID == job1ID {
				second = r.ID
				if r.JobSlug != "" || r.JobTitle != "Go Dev" {
					t.Errorf("queue row = slug %q title %q, want the title without a link", r.JobSlug, r.JobTitle)
				}
			}
		}
		// Only closing the job over it does not bring the page back, and the notice has no link.
		resolve(t, second, `{"close_job":true,"notify_reporter":true}`)
		if got := closedReason(t, slug1); got != "employer_deleted" {
			t.Errorf("closed_reason = %q, want the removal kept", got)
		}
		if d := notifier.sent[len(notifier.sent)-1]; d.Email != "u2@example.test" || d.JobSlug != "" {
			t.Errorf("notice = %+v, want one to u2 without a link", d)
		}
	})

	t.Run("moderator only closes a job reported as fraud: its page stays", func(t *testing.T) {
		const slug = "expired-dev-gamma-ffff6666"
		if _, err := pool.Exec(ctx,
			`INSERT INTO jobs (source, external_id, url, title, public_slug)
			 VALUES ('test', 'report-expired', 'http://example.test/4', 'Expired Dev', $1)`, slug); err != nil {
			t.Fatalf("seed job: %v", err)
		}
		resp, err := app.Test(req(fiber.MethodPost, "/api/v1/jobs/"+slug+"/reports", user1Cookie, `{"reason":"fraud","details":""}`))
		if err != nil {
			t.Fatalf("file: %v", err)
		}
		defer func() { _ = resp.Body.Close() }()
		resolve(t, decodeID(t, resp), `{"close_job":true}`)
		if got := closedReason(t, slug); got != "moderated" {
			t.Errorf("closed_reason = %q, want moderated", got)
		}
	})

	t.Run("the decision response says whether the reporter was notified", func(t *testing.T) {
		resp, err := app.Test(req(fiber.MethodPost, "/api/v1/jobs/"+slug2+"/reports", user2Cookie,
			`{"reason":"spam","details":"this is not a real vacancy"}`))
		if err != nil {
			t.Fatalf("file: %v", err)
		}
		id := decodeID(t, resp)

		before := len(notifier.sent)
		dresp, err := app.Test(req(fiber.MethodPost, "/api/v1/reports/"+itoa(id)+"/dismiss", modCookie,
			`{"reason":"the vacancy checks out","notify_reporter":true}`))
		if err != nil {
			t.Fatalf("dismiss: %v", err)
		}
		var out struct {
			Data struct {
				Notified bool `json:"notified"`
			} `json:"data"`
		}
		if err := json.NewDecoder(dresp.Body).Decode(&out); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if !out.Data.Notified {
			t.Error("notified = false, want true after a delivered notice")
		}
		if len(notifier.sent) != before+1 {
			t.Errorf("notices sent = %d, want one more", len(notifier.sent))
		}
	})

	t.Run("a decision that opts out sends nothing", func(t *testing.T) {
		resp, err := app.Test(req(fiber.MethodPost, "/api/v1/jobs/"+slug2+"/reports", user1Cookie,
			`{"reason":"other","details":"the salary looks wrong"}`))
		if err != nil {
			t.Fatalf("file: %v", err)
		}
		id := decodeID(t, resp)

		before := len(notifier.sent)
		rresp, err := app.Test(req(fiber.MethodPost, "/api/v1/reports/"+itoa(id)+"/resolve", modCookie,
			`{"note":"internal: duplicate of an earlier report"}`))
		if err != nil {
			t.Fatalf("resolve: %v", err)
		}
		var out struct {
			Data struct {
				Notified bool `json:"notified"`
			} `json:"data"`
		}
		if err := json.NewDecoder(rresp.Body).Decode(&out); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if out.Data.Notified {
			t.Error("notified = true for a decision that never asked to notify")
		}
		if len(notifier.sent) != before {
			t.Error("a decision that opted out still sent a notice")
		}
	})

	t.Run("re-resolving a decided report is a 409", func(t *testing.T) {
		resp, err := app.Test(req(fiber.MethodPost, "/api/v1/reports/"+itoa(report1ID)+"/resolve", modCookie, `{"close_job":false}`))
		if err != nil {
			t.Fatalf("re-resolve: %v", err)
		}
		if resp.StatusCode != fiber.StatusConflict {
			t.Errorf("status = %d, want 409", resp.StatusCode)
		}
	})

	t.Run("moderator dismisses a report with a reason (job unchanged)", func(t *testing.T) {
		resp, err := app.Test(req(fiber.MethodPost, "/api/v1/jobs/"+slug2+"/reports", user1Cookie, `{"reason":"not_relevant","details":"looks fine to me"}`))
		if err != nil {
			t.Fatalf("file on job2: %v", err)
		}
		r2ID := decodeID(t, resp)

		dresp, err := app.Test(req(fiber.MethodPost, "/api/v1/reports/"+itoa(r2ID)+"/dismiss", modCookie, `{"reason":"not a real issue"}`))
		if err != nil {
			t.Fatalf("dismiss: %v", err)
		}
		if dresp.StatusCode != fiber.StatusOK {
			t.Fatalf("status = %d, want 200", dresp.StatusCode)
		}
		var status, reviewReason string
		if err := pool.QueryRow(ctx,
			"SELECT status, review_reason FROM job_reports WHERE id = $1", r2ID).Scan(&status, &reviewReason); err != nil {
			t.Fatalf("read back: %v", err)
		}
		if status != "dismissed" || reviewReason != "not a real issue" {
			t.Errorf("status/reason = %q/%q, want dismissed/'not a real issue'", status, reviewReason)
		}
		var closed *time.Time
		if err := pool.QueryRow(ctx, "SELECT closed_at FROM jobs WHERE id = $1", job2ID).Scan(&closed); err != nil {
			t.Fatalf("read job2: %v", err)
		}
		if closed != nil {
			t.Error("dismiss must not close the job")
		}
	})
}

// recordingNotifier stands in for the mail transport: the endpoints are what is under test
// here, not the rendering, so it records the decisions it was handed.
type recordingNotifier struct{ sent []report.Decision }

func (n *recordingNotifier) NotifyDecision(_ context.Context, d report.Decision) error {
	n.sent = append(n.sent, d)
	return nil
}
