package handler

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/strelov1/freehire/internal/platform/json"

	"github.com/strelov1/freehire/internal/application/jobtracking"
	"github.com/strelov1/freehire/internal/engage/reminder"
	"github.com/strelov1/freehire/internal/identity/auth"
)

// stubReminderRepo is a DB-free reminder.Repository that records scheduling calls
// and serves canned settings, so the handler orchestration can be asserted without
// a database.
type stubReminderRepo struct {
	settings reminder.Settings
	upserts  int
	cancels  int
	paid     bool
}

func (r *stubReminderRepo) GetSettings(context.Context, int64) (reminder.Settings, error) {
	return r.settings, nil
}
func (r *stubReminderRepo) UpsertSettings(_ context.Context, _ int64, s reminder.Settings) (reminder.Settings, error) {
	r.settings = s
	return s, nil
}
func (r *stubReminderRepo) HasPushDevice(context.Context, int64) (bool, error) {
	return false, nil
}
func (r *stubReminderRepo) GetScheduleContext(context.Context, int64) (reminder.ScheduleContext, error) {
	// The unconfigured account: the service resolves it to its own defaults, and
	// these tests assert that a save schedules at all, not when.
	return reminder.ScheduleContext{}, nil
}
func (r *stubReminderRepo) UpsertReminder(context.Context, int64, int64, time.Time, []string) error {
	r.upserts++
	return nil
}
func (r *stubReminderRepo) CancelReminder(context.Context, int64, int64) error {
	r.cancels++
	return nil
}

// remindersApp mounts the save/apply/unsave + notification-settings routes on a
// handler whose tracking and reminder services are backed by DB-free stubs. The
// returned repo lets tests assert the orchestration (a save schedules, an
// apply/unsave cancels).
func remindersApp(settings reminder.Settings) (*fiber.App, *auth.Issuer, *stubReminderRepo) {
	iss := auth.NewIssuer("test-secret", time.Hour)
	repo := &stubReminderRepo{settings: settings}
	rem := reminder.New(repo)
	h := &trackingHandlers{
		// Wired the way newTrackingHandlers wires production: the reminder service is
		// tracking's Reminders port, so the scheduling these tests assert on happens in
		// the service every caller shares, not in the Fiber handler.
		tracking: jobtracking.New(stubTrackingRepo{}, jobtracking.WithReminders(rem)),
		reminder: rem,
	}
	app := fiber.New()
	gate := auth.RequireAuth(iss, testVersions)
	app.Post("/api/v1/jobs/:slug/apply", gate, newContract(contractHandlers{trackingHandlers: h}))
	app.Post("/api/v1/jobs/:slug/save", gate, newContract(contractHandlers{trackingHandlers: h}))
	app.Delete("/api/v1/jobs/:slug/save", gate, newContract(contractHandlers{trackingHandlers: h}))
	app.Get("/api/v1/me/notification-settings", gate, newContract(contractHandlers{trackingHandlers: h}))
	app.Put("/api/v1/me/notification-settings", gate, newContract(contractHandlers{trackingHandlers: h}))
	return app, iss, repo
}

func do(t *testing.T, app *fiber.App, method, path, token, body string) *http.Response {
	t.Helper()
	var r *http.Request
	if body != "" {
		r = httptest.NewRequestWithContext(context.Background(), method, path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
	} else {
		r = httptest.NewRequestWithContext(context.Background(), method, path, nil)
	}
	if token != "" {
		r.AddCookie(&http.Cookie{Name: auth.CookieName, Value: token})
	}
	resp, err := app.Test(r)
	if err != nil {
		t.Fatalf("Test: %v", err)
	}
	return resp
}

func TestNotificationSettings_RequiresAuth(t *testing.T) {
	app, _, _ := remindersApp(reminder.Settings{})
	getResp := do(t, app, fiber.MethodGet, "/api/v1/me/notification-settings", "", "")
	defer getResp.Body.Close()
	if got := getResp.StatusCode; got != fiber.StatusUnauthorized {
		t.Errorf("GET status = %d, want 401", got)
	}
	putResp := do(t, app, fiber.MethodPut, "/api/v1/me/notification-settings", "", `{"enabled":false}`)
	defer putResp.Body.Close()
	if got := putResp.StatusCode; got != fiber.StatusUnauthorized {
		t.Errorf("PUT status = %d, want 401", got)
	}
}

func TestSaveJob_SchedulesReminderWhenEnabled(t *testing.T) {
	app, iss, repo := remindersApp(reminder.Settings{Enabled: true, Channels: []string{"email"}})
	token, _ := iss.Issue(7, testTokenVersion)
	saveResp := do(t, app, fiber.MethodPost, "/api/v1/jobs/go-dev/save", token, "")
	defer saveResp.Body.Close()
	if got := saveResp.StatusCode; got != fiber.StatusOK {
		t.Fatalf("status = %d, want 200", got)
	}
	if repo.upserts != 1 {
		t.Errorf("want 1 scheduled reminder, got %d", repo.upserts)
	}
}

func TestSaveJob_DisabledRuleSchedulesNothing(t *testing.T) {
	app, iss, repo := remindersApp(reminder.Settings{Enabled: false})
	token, _ := iss.Issue(7, testTokenVersion)
	resp := do(t, app, fiber.MethodPost, "/api/v1/jobs/go-dev/save", token, "")
	defer resp.Body.Close()
	if repo.upserts != 0 || repo.cancels != 0 {
		t.Errorf("disabled-rule save must be a no-op: upserts=%d cancels=%d", repo.upserts, repo.cancels)
	}
}

func TestApplyAndUnsave_CancelReminder(t *testing.T) {
	app, iss, repo := remindersApp(reminder.Settings{Enabled: true, Channels: []string{"email"}})
	token, _ := iss.Issue(7, testTokenVersion)
	applyResp := do(t, app, fiber.MethodPost, "/api/v1/jobs/go-dev/apply", token, "")
	defer applyResp.Body.Close()
	unsaveResp := do(t, app, fiber.MethodDelete, "/api/v1/jobs/go-dev/save", token, "")
	defer unsaveResp.Body.Close()
	if repo.cancels != 2 {
		t.Errorf("apply + unsave must each cancel, got %d cancels", repo.cancels)
	}
}

func TestUpdateNotificationSettings_RejectsEnabledWithoutChannels(t *testing.T) {
	app, iss, _ := remindersApp(reminder.Settings{})
	token, _ := iss.Issue(7, testTokenVersion)
	resp := do(t, app, fiber.MethodPut, "/api/v1/me/notification-settings", token, `{"enabled":true,"channels":[]}`)
	defer resp.Body.Close()
	if resp.StatusCode != fiber.StatusBadRequest {
		t.Errorf("status = %d, want 400", resp.StatusCode)
	}
}

func TestNotificationSettingsResponse_Shape(t *testing.T) {
	raw, err := json.Marshal(notificationSettingsOut(reminder.Settings{Enabled: true}, false))
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if _, leaked := fields["user_id"]; leaked {
		t.Error("the notification settings must not include user_id")
	}
	if got := string(fields["channels"]); got != "[]" {
		t.Errorf("channels = %s, want [] for a nil slice", got)
	}
	for _, want := range []string{"enabled", "channels", "digest_frequency", "digest_time", "quiet_hours_start", "quiet_hours_end"} {
		if _, ok := fields[want]; !ok {
			t.Errorf("response missing %q", want)
		}
	}
}

func TestNotificationSettingsResponse_FormatsTimesAsHHMM(t *testing.T) {
	digestTime := 9 * time.Hour
	start, end := 22*time.Hour, 8*time.Hour
	resp := notificationSettingsOut(reminder.Settings{
		DigestFrequency: "daily", DigestTime: &digestTime,
		QuietHoursStart: &start, QuietHoursEnd: &end,
	}, false)
	if resp.DigestTime.Null || resp.DigestTime.Value != "09:00" {
		t.Errorf("DigestTime = %v, want \"09:00\"", resp.DigestTime)
	}
	if resp.QuietHoursStart.Null || resp.QuietHoursStart.Value != "22:00" {
		t.Errorf("QuietHoursStart = %v, want \"22:00\"", resp.QuietHoursStart)
	}
	if resp.QuietHoursEnd.Null || resp.QuietHoursEnd.Value != "08:00" {
		t.Errorf("QuietHoursEnd = %v, want \"08:00\"", resp.QuietHoursEnd)
	}
}

func TestNotificationSettingsResponse_NilTimesOmitted(t *testing.T) {
	resp := notificationSettingsOut(reminder.Settings{}, false)
	if !resp.DigestTime.Null || !resp.QuietHoursStart.Null || !resp.QuietHoursEnd.Null {
		t.Errorf("resp = %+v, want all nil times when unset", resp)
	}
}

func TestUpdateNotificationSettings_ParsesHHMM(t *testing.T) {
	app, iss, repo := remindersApp(reminder.Settings{})
	token, _ := iss.Issue(7, testTokenVersion)
	body := `{"enabled":false,"digest_frequency":"daily","digest_time":"09:00","quiet_hours_start":"22:00","quiet_hours_end":"08:00"}`
	resp := do(t, app, fiber.MethodPut, "/api/v1/me/notification-settings", token, body)
	defer resp.Body.Close()
	if resp.StatusCode != fiber.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	if repo.settings.DigestTime == nil || *repo.settings.DigestTime != 9*time.Hour {
		t.Errorf("stored DigestTime = %v, want 9h", repo.settings.DigestTime)
	}
	if repo.settings.QuietHoursStart == nil || *repo.settings.QuietHoursStart != 22*time.Hour {
		t.Errorf("stored QuietHoursStart = %v, want 22h", repo.settings.QuietHoursStart)
	}
}

func TestUpdateNotificationSettings_RejectsMalformedTime(t *testing.T) {
	app, iss, _ := remindersApp(reminder.Settings{})
	token, _ := iss.Issue(7, testTokenVersion)
	resp := do(t, app, fiber.MethodPut, "/api/v1/me/notification-settings", token, `{"digest_frequency":"daily","digest_time":"not-a-time"}`)
	defer resp.Body.Close()
	if resp.StatusCode != fiber.StatusBadRequest {
		t.Errorf("status = %d, want 400", resp.StatusCode)
	}
}

func TestUpdateNotificationSettings_RejectsDailyWithoutDigestTime(t *testing.T) {
	app, iss, _ := remindersApp(reminder.Settings{})
	token, _ := iss.Issue(7, testTokenVersion)
	resp := do(t, app, fiber.MethodPut, "/api/v1/me/notification-settings", token, `{"digest_frequency":"daily"}`)
	defer resp.Body.Close()
	if resp.StatusCode != fiber.StatusBadRequest {
		t.Errorf("status = %d, want 400", resp.StatusCode)
	}
}

func TestUpdateNotificationSettings_PreservesOmittedInboxConsent(t *testing.T) {
	hour := 9 * time.Hour
	app, iss, repo := remindersApp(reminder.Settings{Enabled: true, Channels: []string{"email"}, InboxDigestEnabled: true, DigestFrequency: "interval", DigestTime: &hour})
	token, _ := iss.Issue(7, testTokenVersion)
	resp := do(t, app, fiber.MethodPut, "/api/v1/me/notification-settings", token, `{"enabled":true,"channels":["email"],"digest_frequency":"interval","digest_time":null}`)
	defer resp.Body.Close()
	if resp.StatusCode != fiber.StatusOK {
		t.Fatalf("status=%d", resp.StatusCode)
	}
	if !repo.settings.InboxDigestEnabled || repo.settings.DigestTime == nil || *repo.settings.DigestTime != 9*time.Hour {
		t.Fatalf("legacy save changed inbox consent/time: %+v", repo.settings)
	}
}

func TestUpdateNotificationSettings_ExplicitInboxOptOut(t *testing.T) {
	hour := 9 * time.Hour
	app, iss, repo := remindersApp(reminder.Settings{Enabled: true, Channels: []string{"email"}, InboxDigestEnabled: true, DigestFrequency: "daily", DigestTime: &hour})
	token, _ := iss.Issue(7, testTokenVersion)
	resp := do(t, app, fiber.MethodPut, "/api/v1/me/notification-settings", token, `{"enabled":true,"channels":["email"],"digest_frequency":"daily","digest_time":"09:00","inbox_digest_enabled":false}`)
	defer resp.Body.Close()
	if resp.StatusCode != fiber.StatusOK {
		t.Fatalf("status=%d", resp.StatusCode)
	}
	if repo.settings.InboxDigestEnabled {
		t.Fatal("explicit inbox opt-out was ignored")
	}
}

func (r *stubReminderRepo) HasPaidPlan(context.Context, int64) (bool, error) { return r.paid, nil }

func TestInboxDigestEnableRequiresPaidTier(t *testing.T) {
	for _, paid := range []bool{false, true} {
		app, iss, repo := remindersApp(reminder.Settings{})
		repo.paid = paid
		token, _ := iss.Issue(7, testTokenVersion)
		resp := do(t, app, fiber.MethodPut, "/api/v1/me/notification-settings", token, `{"enabled":true,"channels":["email"],"digest_frequency":"daily","digest_time":"09:00","inbox_digest_enabled":true}`)
		want := fiber.StatusPaymentRequired
		if paid {
			want = fiber.StatusOK
		}
		if resp.StatusCode != want {
			t.Fatalf("paid=%v status=%d want=%d", paid, resp.StatusCode, want)
		}
		resp.Body.Close()
	}
}

func TestApplicationDigestConsentSurvivesLegacySettingsUpdate(t *testing.T) {
	hour := 9 * time.Hour
	app, iss, repo := remindersApp(reminder.Settings{Enabled: true, Channels: []string{"email"}, ApplicationDigestEnabled: true, DigestFrequency: "interval", DigestTime: &hour})
	token, _ := iss.Issue(7, testTokenVersion)
	resp := do(t, app, fiber.MethodPut, "/api/v1/me/notification-settings", token, `{"enabled":true,"channels":["email"],"digest_frequency":"interval"}`)
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("status=%d", resp.StatusCode)
	}
	if !repo.settings.ApplicationDigestEnabled || repo.settings.DigestTime == nil || *repo.settings.DigestTime != hour {
		t.Fatalf("legacy update lost consent/time: %+v", repo.settings)
	}
}

func putSettings(t *testing.T, app *fiber.App, token, body string) (int, string) {
	t.Helper()
	resp := do(t, app, fiber.MethodPut, "/api/v1/me/notification-settings", token, body)
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(raw)
}

func TestFreeAccountGetsPaymentRequiredForFasterAlerts(t *testing.T) {
	for _, freq := range []string{`"digest_frequency":"instant"`, `"digest_frequency":"interval","digest_interval_hours":2`} {
		app, iss, repo := remindersApp(reminder.Settings{DigestFrequency: "daily"})
		token, _ := iss.Issue(7, testTokenVersion)
		status, body := putSettings(t, app, token, `{"enabled":true,"channels":["email"],"digest_time":"09:00",`+freq+`}`)
		if status != fiber.StatusPaymentRequired || !strings.Contains(body, "Saved-search alerts faster than daily need Pro or Ultra") {
			t.Errorf("%s: status=%d body=%s, want 402 naming the paid alert benefit", freq, status, body)
		}
		if repo.settings.DigestFrequency != "daily" {
			t.Errorf("%s: refused request stored %q", freq, repo.settings.DigestFrequency)
		}
	}
}

func TestFreeAccountWithHistoricalFastPreferenceKeepsEditingSettings(t *testing.T) {
	hour := 9 * time.Hour
	app, iss, repo := remindersApp(reminder.Settings{
		Enabled: true, Channels: []string{"email"}, DigestFrequency: "instant", DigestTime: &hour, DigestIntervalHours: 1,
	})
	token, _ := iss.Issue(7, testTokenVersion)

	// The page reads the account, and the unrelated edit sends the whole rule back.
	get := do(t, app, fiber.MethodGet, "/api/v1/me/notification-settings", token, "")
	defer get.Body.Close()
	raw, _ := io.ReadAll(get.Body)
	var read struct {
		Data struct {
			DigestFrequency       string `json:"digest_frequency"`
			FasterAlertsAvailable bool   `json:"faster_alerts_available"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &read); err != nil {
		t.Fatalf("decode %s: %v", raw, err)
	}
	if read.Data.DigestFrequency != "instant" || read.Data.FasterAlertsAvailable {
		t.Fatalf("read = %+v, want the stored instant preference flagged as unavailable", read.Data)
	}

	// The page spreads what it read into the write, so the response-only flag rides along.
	status, body := putSettings(t, app, token, `{"enabled":true,"channels":["email","telegram"],"digest_frequency":"instant","faster_alerts_available":false,"digest_time":"09:00","digest_interval_hours":1,"quiet_hours_start":"22:00","quiet_hours_end":"08:00"}`)
	if status != fiber.StatusOK {
		t.Fatalf("unrelated edit refused: %d %s", status, body)
	}
	if repo.settings.DigestFrequency != "instant" {
		t.Fatalf("preference rewritten to %q; it must survive for a renewal", repo.settings.DigestFrequency)
	}
	// Opting out stays open too.
	if status, body := putSettings(t, app, token, `{"enabled":false,"channels":[],"digest_frequency":"instant","digest_time":"09:00"}`); status != fiber.StatusOK {
		t.Fatalf("opt-out refused: %d %s", status, body)
	}
}

func TestPaidAccountReadsFasterAlertsAvailableAndMayChoose(t *testing.T) {
	app, iss, repo := remindersApp(reminder.Settings{DigestFrequency: "daily"})
	repo.paid = true
	token, _ := iss.Issue(7, testTokenVersion)
	status, body := putSettings(t, app, token, `{"enabled":true,"channels":["email"],"digest_frequency":"instant","digest_time":"09:00"}`)
	if status != fiber.StatusOK || !strings.Contains(body, `"faster_alerts_available":true`) || !strings.Contains(body, `"digest_frequency":"instant"`) {
		t.Fatalf("paid instant: %d %s", status, body)
	}
}
