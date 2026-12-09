package atsapply

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/strelov1/freehire/internal/application/autoapply"
	"github.com/strelov1/freehire/internal/platform/json"
)

// fakeSessionServer serves one result per created run, in order, and records each
// creation body. Every run belongs to session sess-1.
type fakeSessionServer struct {
	mu      sync.Mutex
	results []string
	bodies  []map[string]any
}

func (f *fakeSessionServer) start(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/runs":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			f.bodies = append(f.bodies, body)
			_, _ = w.Write([]byte(`{"id":"run-` + strconv.Itoa(len(f.bodies)) + `","status":"queued","sessionId":"sess-1"}`))
		case strings.HasSuffix(r.URL.Path, "/status"):
			_, _ = w.Write([]byte(`{"status":"completed"}`))
		case strings.HasPrefix(r.URL.Path, "/runs/run-"):
			n, _ := strconv.Atoi(strings.TrimPrefix(r.URL.Path, "/runs/run-"))
			n--
			encoded, _ := json.Marshal(f.results[n])
			_, _ = w.Write([]byte(`{"id":"x","status":"completed","sessionId":"sess-1","result":` + string(encoded) + `,"totalCostUsd":"0.01"}`))
		default:
			t.Fatalf("unexpected browser-use request: %s %s", r.Method, r.URL.Path)
		}
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

// fakeCodes is a mailbox whose code shows up on the arriveOn-th look (0: never).
type fakeCodes struct {
	connected bool
	code      string
	arriveOn  int
	looks     int
	since     time.Time
}

func (f *fakeCodes) Connected(context.Context, int64) bool { return f.connected }

func (f *fakeCodes) Find(_ context.Context, _ int64, since time.Time) (string, bool, error) {
	f.looks++
	f.since = since
	if f.arriveOn > 0 && f.looks >= f.arriveOn {
		return f.code, true, nil
	}
	return "", false, nil
}

func newCodeExecutor(t *testing.T, srv *fakeSessionServer, codes EmailCodeSource) *BrowserUseExecutor {
	t.Helper()
	t.Setenv("AUTO_APPLY_BROWSERUSE_ENFORCE", "1")
	e := newTestBrowserUseExecutor(srv.start(t)).WithEmailCodes(codes)
	e.pollInterval = time.Millisecond
	e.codePoll = time.Millisecond
	e.codeWait = 50 * time.Millisecond
	return e
}

var greenhouseClaim = autoapply.Claimed{QueueID: 7, UserID: 42, Provider: "greenhouse"}

func TestEmailCode_TheCodeFromGmailIsEnteredInAFollowUpRunInTheSameSession(t *testing.T) {
	srv := &fakeSessionServer{results: []string{"Filled and clicked submit.\nNEEDS_EMAIL_CODE", "CONFIRMED: Thank you for applying"}}
	codes := &fakeCodes{connected: true, code: "aB3dE5gH", arriveOn: 2}
	e := newCodeExecutor(t, srv, codes)

	before := time.Now()
	result, handled, err := e.submit(context.Background(), greenhouseClaim, Plan{}, nil, "https://job-boards.greenhouse.io/acme/jobs/1", nil)
	if err != nil || !handled {
		t.Fatalf("submit: handled=%v err=%v", handled, err)
	}
	if result.Status != autoapply.StatusApplied {
		t.Fatalf("result = %+v, want applied", result)
	}
	if len(srv.bodies) != 2 {
		t.Fatalf("runs created = %d, want the fill run and one follow-up", len(srv.bodies))
	}
	first, follow := srv.bodies[0], srv.bodies[1]
	if !strings.Contains(first["task"].(string), string(outcomeNeedsEmailCode)) || first["keepAlive"] != float64(600) {
		t.Errorf("first run = %v, want the code instruction and a 600s keepAlive", first)
	}
	if follow["sessionId"] != "sess-1" || !strings.Contains(follow["task"].(string), "aB3dE5gH") {
		t.Errorf("follow-up run = %v, want session sess-1 and the code in its task", follow)
	}
	if !codes.since.Before(before) {
		t.Errorf("mailbox searched since %s, want before the run started (%s)", codes.since, before)
	}
}

func TestEmailCode_NoCodeInTimeParksWithoutAFollowUp(t *testing.T) {
	srv := &fakeSessionServer{results: []string{"NEEDS_EMAIL_CODE"}}
	e := newCodeExecutor(t, srv, &fakeCodes{connected: true})

	result, _, err := e.submit(context.Background(), greenhouseClaim, Plan{}, nil, "https://job-boards.greenhouse.io/acme/jobs/1", nil)
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	if result.Status != autoapply.StatusParked || result.Reason != reasonEmailSecurityCode {
		t.Fatalf("result = %+v, want parked with the security-code reason", result)
	}
	if len(srv.bodies) != 1 {
		t.Errorf("runs created = %d, want no follow-up", len(srv.bodies))
	}
}

// A rejected code comes back as the follow-up's own park, never as a second fill.
func TestEmailCode_AFollowUpThatCannotSubmitParks(t *testing.T) {
	srv := &fakeSessionServer{results: []string{"NEEDS_EMAIL_CODE", "PARKED: the code was rejected"}}
	e := newCodeExecutor(t, srv, &fakeCodes{connected: true, code: "AAAABBBB", arriveOn: 1})

	result, _, _ := e.submit(context.Background(), greenhouseClaim, Plan{}, nil, "https://job-boards.greenhouse.io/acme/jobs/1", nil)
	if result.Status != autoapply.StatusParked || result.Reason != "the code was rejected" {
		t.Fatalf("result = %+v, want the follow-up's park", result)
	}
}

func TestEmailCode_WithoutAConnectedGmailTheTaskIsUnchanged(t *testing.T) {
	for _, tc := range []struct {
		name    string
		claimed autoapply.Claimed
		codes   *fakeCodes
	}{
		{"no connected gmail", greenhouseClaim, &fakeCodes{connected: false}},
		{"not greenhouse", autoapply.Claimed{UserID: 42, Provider: "ashby"}, &fakeCodes{connected: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := &fakeSessionServer{results: []string{"PARKED: The page requires an 8-character security code."}}
			e := newCodeExecutor(t, srv, tc.codes)

			result, _, _ := e.submit(context.Background(), tc.claimed, Plan{}, nil, "https://example.com/apply", nil)
			if result.Status != autoapply.StatusParked || result.Reason != "The page requires an 8-character security code." {
				t.Fatalf("result = %+v, want the agent's own park", result)
			}
			if task := srv.bodies[0]["task"].(string); strings.Contains(task, string(outcomeNeedsEmailCode)) {
				t.Error("task asks for NEEDS_EMAIL_CODE for a run that cannot read the code")
			}
			if _, ok := srv.bodies[0]["keepAlive"]; ok {
				t.Error("keepAlive set for a run that will never have a follow-up")
			}
			if tc.codes.looks != 0 {
				t.Errorf("mailbox read %d times, want never", tc.codes.looks)
			}
		})
	}
}

// A marker the task never asked for is read as the park it describes; the mailbox stays unread.
func TestEmailCode_AnUnaskedMarkerParks(t *testing.T) {
	srv := &fakeSessionServer{results: []string{"NEEDS_EMAIL_CODE"}}
	codes := &fakeCodes{connected: false, code: "AAAABBBB", arriveOn: 1}
	e := newCodeExecutor(t, srv, codes)

	result, _, _ := e.submit(context.Background(), greenhouseClaim, Plan{}, nil, "https://job-boards.greenhouse.io/acme/jobs/1", nil)
	if result.Status != autoapply.StatusParked || result.Reason != reasonEmailSecurityCode || codes.looks != 0 || len(srv.bodies) != 1 {
		t.Fatalf("result = %+v, looks = %d, runs = %d; want a park, no mailbox read, no follow-up", result, codes.looks, len(srv.bodies))
	}
}
