package handler

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"

	"github.com/strelov1/freehire/internal/candidate/linkedinprofile"
	"github.com/strelov1/freehire/internal/platform/json"
)

// fakeLinkedIn answers every fetch with text or err, and records the address it was asked for.
type fakeLinkedIn struct {
	text     string
	err      error
	asked    []string
	deadline time.Time
}

func (f *fakeLinkedIn) Fetch(ctx context.Context, profileURL string) (string, error) {
	f.asked = append(f.asked, profileURL)
	f.deadline, _ = ctx.Deadline()
	return f.text, f.err
}

func postOnboardingLinkedIn(t *testing.T, h *resumeHandlers, url string) (int, string) {
	t.Helper()
	app := fiber.New(fiber.Config{ErrorHandler: RenderError})
	app.Post("/onboarding/linkedin", h.ParseOnboardingLinkedIn)
	body, _ := json.Marshal(map[string]string{"url": url})
	req := httptest.NewRequestWithContext(context.Background(), fiber.MethodPost, "/onboarding/linkedin", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(raw)
}

func TestParseOnboardingLinkedIn_ReadsTheProfileAsACV(t *testing.T) {
	model := &capturingModel{}
	h := onboardingHandlersWith(t, model.client(t, onboardingModelJSON), newReadCountingKeys())
	li := &fakeLinkedIn{text: onboardingCV}
	h.linkedIn = li

	status, raw := postOnboardingLinkedIn(t, h, "linkedin.com/in/jane-doe?trk=share")
	if status != fiber.StatusOK {
		t.Fatalf("status = %d, want 200: %s", status, raw)
	}
	if len(li.asked) != 1 || li.asked[0] != "https://www.linkedin.com/in/jane-doe/" {
		t.Errorf("fetched %v, want the canonical profile address", li.asked)
	}
	var out struct {
		Data struct {
			StructuredAvailable bool     `json:"structured_available"`
			FirstName           string   `json:"first_name"`
			Skills              []string `json:"skills"`
			CVText              string   `json:"cv_text"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		t.Fatalf("decode: %v: %s", err, raw)
	}
	d := out.Data
	if !d.StructuredAvailable || d.FirstName != "Jane" || len(d.Skills) == 0 {
		t.Errorf("read = %+v, want the CV read of the profile text", d)
	}
	if left := time.Until(li.deadline); li.deadline.IsZero() || left > onboardingLinkedInBudget {
		t.Errorf("fetch deadline %v away, want the import's shared %v budget", left, onboardingLinkedInBudget)
	}
	if d.CVText != onboardingCV {
		t.Errorf("cv_text = %q, want the profile text the account will store", d.CVText)
	}
}

func TestParseOnboardingLinkedIn_Refusals(t *testing.T) {
	cases := []struct {
		name   string
		reader linkedInProfileReader
		url    string
		want   int
	}{
		{"off", nil, "linkedin.com/in/jane", fiber.StatusNotImplemented},
		{"not a profile", &fakeLinkedIn{text: onboardingCV}, "https://example.com/in/jane", fiber.StatusBadRequest},
		{"company page", &fakeLinkedIn{text: onboardingCV}, "linkedin.com/company/acme", fiber.StatusBadRequest},
		{"private profile", &fakeLinkedIn{err: linkedinprofile.ErrUnavailable}, "linkedin.com/in/jane", fiber.StatusUnprocessableEntity},
		{"fetch failed", &fakeLinkedIn{err: errors.New("scraplingfetch: GET https://www.linkedin.com/in/jane/: timeout")}, "linkedin.com/in/jane", fiber.StatusBadGateway},
		{"empty profile", &fakeLinkedIn{text: "  "}, "linkedin.com/in/jane", fiber.StatusUnprocessableEntity},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := &resumeHandlers{linkedIn: tc.reader}
			status, raw := postOnboardingLinkedIn(t, h, tc.url)
			if status != tc.want {
				t.Fatalf("status = %d, want %d: %s", status, tc.want, raw)
			}
			if strings.Contains(raw, "cv_text") {
				t.Errorf("a refusal carries profile text: %s", raw)
			}
		})
	}
}

func TestProfileAddressRedaction(t *testing.T) {
	msg := `Get "https://www.linkedin.com/in/new-name/": EOF (from linkedin.com/in/old-name)`
	got := profileAddressRe.ReplaceAllString(msg, "<profile>")
	if strings.Contains(got, "name") {
		t.Fatalf("a profile address survived: %q", got)
	}
}
