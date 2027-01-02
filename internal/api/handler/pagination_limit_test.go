package handler

import (
	"context"
	"errors"
	"io"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"
)

// unreadableLimits have no page size to serve: not a whole number, or below the contract's
// floor of 1 ("Page size, 1–100"). A limit above the ceiling still has one, the ceiling.
var unreadableLimits = []string{"abc", "2.5", "0", "-5", "1e3", "%20", "%ZZ"}

// limitedListRoutes are the public list endpoints that take `limit`, each driven through the
// register that really mounts it, at a target carrying any other param the endpoint requires.
// The handlers are zero-valued, as in windowedListRoutes: a request that gets past the page
// params nil-dereferences into recover and answers 500, so a 400 proves the limit was refused
// before any database work.
var limitedListRoutes = []struct {
	name   string
	mount  func() *fiber.App
	target string
}{
	{"GET /jobs", func() *fiber.App { return mountWindowed(jobsRegister) }, "/api/v1/jobs"},
	// The feed needs a position before it reads anything; the zero cursor is one.
	{"GET /jobs/changes", func() *fiber.App { return mountWindowed(jobsRegister) }, "/api/v1/jobs/changes?cursor=" + changesCursor{}.encode()},
	{"GET /jobs/:slug/copies", func() *fiber.App { return mountWindowed(jobsRegister) }, "/api/v1/jobs/a-job/copies"},
	{"GET /jobs/:slug/similar", func() *fiber.App { return mountWindowed(searchRegister) }, "/api/v1/jobs/a-job/similar"},
	{"GET /companies", func() *fiber.App { return mountWindowed(companiesRegister) }, "/api/v1/companies"},
	{"GET /companies/:slug", func() *fiber.App { return mountWindowed(companiesRegister) }, "/api/v1/companies/acme"},
	{"GET /companies/:slug/closed-jobs", func() *fiber.App { return mountWindowed(companiesRegister) }, "/api/v1/companies/acme/closed-jobs"},
	{"GET /companies/:slug/feedback", func() *fiber.App {
		h := &companyFeedbackHandlers{}
		return mountWindowed(func(api fiber.Router, _ middleware) {
			h.registerPublic(api, newContract(contractHandlers{companyFeedbackHandlers: h}))
		})
	}, "/api/v1/companies/acme/feedback"},
	{"GET /events", func() *fiber.App {
		h := &eventsHandlers{}
		return mountWindowed(func(api fiber.Router, _ middleware) {
			h.register(api, newContract(contractHandlers{eventsHandlers: h}))
		})
	}, "/api/v1/events"},
	{"GET /courses", func() *fiber.App {
		h := &coursesHandlers{}
		return mountWindowed(func(api fiber.Router, _ middleware) {
			h.register(api, newContract(contractHandlers{coursesHandlers: h}))
		})
	}, "/api/v1/courses"},
}

func searchRegister(api fiber.Router, mw middleware) {
	h := &searchHandlers{}
	h.register(api, mw, newContract(contractHandlers{searchHandlers: h}))
}

// withQuery appends query to target, which may already carry one.
func withQuery(target, query string) string {
	if strings.Contains(target, "?") {
		return target + "&" + query
	}
	return target + "?" + query
}

func limitGet(t *testing.T, app *fiber.App, target string) (status int, body string) {
	t.Helper()
	resp, err := app.Test(httptest.NewRequestWithContext(context.Background(), fiber.MethodGet, target, nil))
	if err != nil {
		t.Fatalf("GET %s: %v", target, err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read %s: %v", target, err)
	}
	return resp.StatusCode, string(b)
}

// TestListRoutesRefuseAnUnreadableLimit: served as the default, or as 1, such a limit would
// answer 200 with a page the caller did not ask for.
func TestListRoutesRefuseAnUnreadableLimit(t *testing.T) {
	for _, route := range limitedListRoutes {
		t.Run(route.name, func(t *testing.T) {
			for _, limit := range unreadableLimits {
				status, body := limitGet(t, route.mount(), withQuery(route.target, "limit="+limit))
				if status != fiber.StatusBadRequest || !strings.Contains(body, "limit") {
					t.Errorf("limit=%s: %d %s, want a 400 that names the limit", limit, status, body)
				}
			}
		})
	}
}

// TestListRoutesServeALimitAboveTheCeiling is the control: a limit above the ceiling, or an
// empty one, is not refused. It reaches the zero-valued handler (500), which also proves the
// sibling test drives a real route rather than a 404.
func TestListRoutesServeALimitAboveTheCeiling(t *testing.T) {
	for _, route := range limitedListRoutes {
		t.Run(route.name, func(t *testing.T) {
			for _, query := range []string{"limit=1000", "limit="} {
				status, body := limitGet(t, route.mount(), withQuery(route.target, query))
				if status == fiber.StatusBadRequest || status == fiber.StatusNotFound {
					t.Errorf("%s: %d %s, want the request to reach the handler", query, status, body)
				}
			}
		})
	}
}

// TestListRoutesRefuseAMalformedFirstLimit covers the two ways a raw `limit` pair fails
// to decode at all (bad percent escapes, and the semicolon ParseQuery refuses), plus the
// repeated-parameter rule: the first pair decides, so a malformed second pair after an
// empty first one still serves the default, while a malformed first one is refused.
func TestListRoutesRefuseAMalformedFirstLimit(t *testing.T) {
	for _, route := range limitedListRoutes {
		t.Run(route.name, func(t *testing.T) {
			for _, query := range []string{"limit=1;bad", "limit=%ZZ&limit=5"} {
				status, body := limitGet(t, route.mount(), withQuery(route.target, query))
				if status != fiber.StatusBadRequest || !strings.Contains(body, "limit") {
					t.Errorf("%s: %d %s, want a 400 that names the limit", query, status, body)
				}
			}
			status, body := limitGet(t, route.mount(), withQuery(route.target, "limit=&limit=%ZZ"))
			if status == fiber.StatusBadRequest || status == fiber.StatusNotFound {
				t.Errorf("limit=&limit=%%ZZ: %d %s, want the empty first limit to serve the default", status, body)
			}
		})
	}
}

// TestJobSearchLimitIsRefusedOrLowered drives both search endpoints with a working searcher:
// an unreadable limit never reaches the index, and one above the ceiling is served at it.
func TestJobSearchLimitIsRefusedOrLowered(t *testing.T) {
	apps := map[string]func(searcher) *fiber.App{
		"/api/v1/jobs/search":       searchApp,
		"/api/v1/agent/jobs/search": func(s searcher) *fiber.App { return agentSearchApp(s, &fakeDescriptions{}) },
	}
	for path, mount := range apps {
		t.Run(path, func(t *testing.T) {
			for _, limit := range unreadableLimits {
				fake := &fakeSearcher{}
				status, body := doGet(t, mount(fake), path+"?q=go&limit="+limit)
				if msg, _ := body["error"].(string); status != fiber.StatusBadRequest || !strings.Contains(msg, "limit") {
					t.Errorf("limit=%s: %d %v, want a 400 that names the limit", limit, status, body)
				}
				if fake.got.Limit != 0 {
					t.Errorf("limit=%s reached the index with limit %d", limit, fake.got.Limit)
				}
			}

			fake := &fakeSearcher{}
			status, body := doGet(t, mount(fake), path+"?q=go&limit=1000")
			if status != fiber.StatusOK {
				t.Fatalf("limit=1000: status %d %v, want 200", status, body)
			}
			if meta := body["meta"].(map[string]any); fake.got.Limit != maxLimit || meta["limit"] != float64(maxLimit) {
				t.Errorf("limit=1000: index limit %d, meta.limit %v; want both %d", fake.got.Limit, meta["limit"], maxLimit)
			}
		})
	}
}

func TestPageLimit(t *testing.T) {
	for raw, want := range map[string]int{
		"":    defaultLimit,
		"1":   1,
		"+5":  5,
		"100": maxLimit,
		"101": maxLimit,
		// Past int4, and past what an int holds: still whole numbers above the ceiling.
		"3000000000":           maxLimit,
		"99999999999999999999": maxLimit,
	} {
		if got, err := pageLimit(raw, defaultLimit, maxLimit); err != nil || got != want {
			t.Errorf("pageLimit(%q) = %d, %v; want %d", raw, got, err, want)
		}
	}
	for _, raw := range []string{"abc", "2.5", "0", "-5", "-3000000000", "-99999999999999999999", " 5", "0x10", "4294967296x", "99999999999999999999.5"} {
		var fe *fiber.Error
		if _, err := pageLimit(raw, defaultLimit, maxLimit); !errors.As(err, &fe) || fe.Code != fiber.StatusBadRequest {
			t.Errorf("pageLimit(%q) err = %v, want a 400", raw, err)
		}
	}
}
