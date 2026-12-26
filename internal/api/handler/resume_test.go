package handler

import (
	"bytes"
	"context"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/strelov1/freehire/internal/platform/json"

	"github.com/strelov1/freehire/internal/candidate/resume"
	"github.com/strelov1/freehire/internal/identity/auth"
	"github.com/strelov1/freehire/internal/identity/userprofile"
)

// resumeApp mounts the extraction endpoint through the real register, behind a real
// optional session gate. The handler needs no service dependency (extraction is
// stateless: PDF/text -> skilltag), so a bare API with an issuer is enough.
func resumeApp(t *testing.T) (*fiber.App, string) {
	t.Helper()
	return resumeAppWith(t, &resumeHandlers{})
}

// resumeAppWith is resumeApp over a given handler. Requests may carry an
// X-Forwarded-For, which the app believes, so a test can speak as distinct addresses.
func resumeAppWith(t *testing.T, h *resumeHandlers) (*fiber.App, string) {
	t.Helper()
	iss := auth.NewIssuer("test-secret", time.Hour)
	token, err := iss.Issue(1, testTokenVersion)
	if err != nil {
		t.Fatalf("issue token: %v", err)
	}
	app := fiber.New(fiber.Config{ErrorHandler: RenderError, ProxyHeader: fiber.HeaderXForwardedFor})
	cookie := auth.RequireAuth(iss, testVersions)
	h.register(app, middleware{
		optional: auth.OptionalAuth(iss, testVersions, nil),
		cookie:   cookie,
		key:      cookie,
		paidAI:   markPaidAI,
	}, newContract(contractHandlers{resumeHandlers: h}))
	return app, token
}

func postResumeJSON(t *testing.T, app *fiber.App, body, token string) *http.Response {
	t.Helper()
	req := httptest.NewRequestWithContext(context.Background(), fiber.MethodPost, "/me/resume/extract", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: token})
	}
	resp, err := app.Test(req)
	if err != nil {
		t.Fatalf("Test: %v", err)
	}
	return resp
}

func postResumeFile(t *testing.T, app *fiber.App, filename string, content []byte, token string) *http.Response {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	fw, err := w.CreateFormFile("file", filename)
	if err != nil {
		t.Fatalf("CreateFormFile: %v", err)
	}
	if _, err := fw.Write(content); err != nil {
		t.Fatalf("write: %v", err)
	}
	_ = w.Close()

	req := httptest.NewRequestWithContext(context.Background(), fiber.MethodPost, "/me/resume/extract", &buf)
	req.Header.Set("Content-Type", w.FormDataContentType())
	if token != "" {
		req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: token})
	}
	resp, err := app.Test(req)
	if err != nil {
		t.Fatalf("Test: %v", err)
	}
	return resp
}

func decodeSkills(t *testing.T, resp *http.Response) []string {
	t.Helper()
	var got struct {
		Data struct {
			Skills []string `json:"skills"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	return got.Data.Skills
}

// A signed-out visitor is served — the AI search lets a guest attach a CV — and nothing
// of theirs is kept: storage is configured here, and the guest path must not touch it.
func TestExtractResumeProfile_GuestIsServedAndNothingStored(t *testing.T) {
	blobs := newFakeResumeBlobs()
	repo := &fakeResumeRepo{}
	app, _ := resumeAppWith(t, &resumeHandlers{resume: resume.New(blobs, repo)})

	resp := postResumeJSON(t, app, `{"text":"Experienced with PostgreSQL, Kubernetes and Docker."}`, "")
	defer resp.Body.Close()
	if resp.StatusCode != fiber.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	if got := decodeSkills(t, resp); strings.Join(got, ",") != "docker,kubernetes,postgresql" {
		t.Errorf("skills = %v, want [docker kubernetes postgresql]", got)
	}
	if len(blobs.objs) != 0 {
		t.Errorf("stored %d objects for a guest, want none", len(blobs.objs))
	}
	if repo.set {
		t.Error("recorded a résumé pointer for a guest")
	}
}

// A signed-in caller is unchanged: with storage configured, the upload is stored.
func TestExtractResumeProfile_SignedInStillStores(t *testing.T) {
	blobs := newFakeResumeBlobs()
	app, token := resumeAppWith(t, &resumeHandlers{resume: resume.New(blobs, &fakeResumeRepo{})})

	resp := postResumeJSON(t, app, `{"text":"Experienced with PostgreSQL."}`, token)
	defer resp.Body.Close()
	if resp.StatusCode != fiber.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	if len(blobs.objs) != 1 {
		t.Errorf("stored %d objects for a signed-in caller, want 1", len(blobs.objs))
	}
	var result struct {
		Data struct {
			Stored bool `json:"stored"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !result.Data.Stored {
		t.Error("the response did not confirm storage")
	}
}

// A signed-in upload fills the profile from the CV, making one for an account with none,
// and reports what it added.
func TestExtractResumeProfile_SignedInFillsTheProfile(t *testing.T) {
	repo := &fakeProfileRepo{getErr: userprofile.ErrNotFound}
	app, token := resumeAppWith(t, &resumeHandlers{userProfile: userprofile.New(repo)})

	resp := postResumeJSON(t, app, `{"text":"Senior Backend Engineer\nExperienced with PostgreSQL and Docker."}`, token)
	defer resp.Body.Close()
	if resp.StatusCode != fiber.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	if repo.creates != 1 {
		t.Fatalf("profile creates = %d, want 1", repo.creates)
	}
	if got := strings.Join(repo.upserted.Skills, ","); got != "docker,postgresql" {
		t.Errorf("profile skills = %q, want docker,postgresql", got)
	}
	if got := strings.Join(repo.upserted.Specializations, ","); got != "backend" {
		t.Errorf("profile specializations = %q, want backend", got)
	}
	var body struct {
		Data struct {
			Profile *userprofile.ResumeMerge `json:"profile"`
			Stored  *bool                    `json:"stored"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.Data.Stored == nil || *body.Data.Stored {
		t.Error("the response must report that storage was unavailable")
	}
	if body.Data.Profile == nil || body.Data.Profile.AddedSkills != 2 {
		t.Errorf("profile = %+v, want 2 skills added", body.Data.Profile)
	}
}

// A guest's CV fills no profile: there is no account to hold one.
func TestExtractResumeProfile_GuestFillsNoProfile(t *testing.T) {
	repo := &fakeProfileRepo{getErr: userprofile.ErrNotFound}
	app, _ := resumeAppWith(t, &resumeHandlers{userProfile: userprofile.New(repo)})

	resp := postResumeJSON(t, app, `{"text":"Experienced with PostgreSQL."}`, "")
	defer resp.Body.Close()
	if repo.creates != 0 {
		t.Errorf("profile creates = %d for a guest, want 0", repo.creates)
	}
}

// Storing the CV starts the parse, which fills the profile, so a new user's profile is made first.
func TestExtractResumeProfile_MakesTheProfileBeforeStoringTheCV(t *testing.T) {
	cv := &fakeResumeRepo{}
	repo := &fakeProfileRepo{getFn: func() (userprofile.Profile, error) {
		if cv.set {
			t.Error("the CV was stored before the profile was made")
		}
		return userprofile.Profile{}, userprofile.ErrNotFound
	}}
	app, token := resumeAppWith(t, &resumeHandlers{
		userProfile: userprofile.New(repo),
		resume:      resume.New(newFakeResumeBlobs(), cv),
	})

	resp := postResumeJSON(t, app, `{"text":"Experienced with PostgreSQL."}`, token)
	defer resp.Body.Close()
	if repo.creates != 1 || !cv.set {
		t.Errorf("profile creates = %d, CV stored = %v, want both", repo.creates, cv.set)
	}
}

// A guest may not post an encoded body, for the reason RoastCV refuses one: Fiber
// decompresses it with no ceiling, and no account stands behind the request.
func TestExtractResumeProfile_RefusesAGuestsEncodedBody(t *testing.T) {
	app, _ := resumeApp(t)
	req := httptest.NewRequestWithContext(context.Background(), fiber.MethodPost,
		"/me/resume/extract", strings.NewReader(`{"text":"Go"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(fiber.HeaderContentEncoding, "gzip")
	resp, err := app.Test(req)
	if err != nil {
		t.Fatalf("Test: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != fiber.StatusUnsupportedMediaType {
		t.Fatalf("status = %d, want 415", resp.StatusCode)
	}
}

func TestExtractResumeProfile_Text(t *testing.T) {
	app, token := resumeApp(t)
	resp := postResumeJSON(t, app, `{"text":"Experienced with PostgreSQL, Kubernetes and Docker."}`, token)
	defer resp.Body.Close()
	if resp.StatusCode != fiber.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	got := decodeSkills(t, resp)
	if strings.Join(got, ",") != "docker,kubernetes,postgresql" {
		t.Errorf("skills = %v, want [docker kubernetes postgresql]", got)
	}
}

func TestExtractResumeProfile_TextNoSkills(t *testing.T) {
	app, token := resumeApp(t)
	resp := postResumeJSON(t, app, `{"text":"I like long walks on the beach."}`, token)
	defer resp.Body.Close()
	if resp.StatusCode != fiber.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	body, _ := io.ReadAll(resp.Body)
	// Must serialize as an empty array, not null, so the client always gets a list.
	if !strings.Contains(string(body), `"skills":[]`) {
		t.Errorf("body = %s, want skills:[]", body)
	}
}

func TestExtractResumeProfile_EmptyText(t *testing.T) {
	app, token := resumeApp(t)
	resp := postResumeJSON(t, app, `{"text":"   "}`, token)
	defer resp.Body.Close()
	if resp.StatusCode != fiber.StatusBadRequest {
		t.Errorf("status = %d, want 400", resp.StatusCode)
	}
}

func TestExtractResumeProfile_PDF(t *testing.T) {
	pdf, err := os.ReadFile("testdata/resume_sample.pdf")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	app, token := resumeApp(t)
	resp := postResumeFile(t, app, "resume.pdf", pdf, token)
	defer resp.Body.Close()
	if resp.StatusCode != fiber.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	got := decodeSkills(t, resp)
	if strings.Join(got, ",") != "docker,kubernetes,postgresql" {
		t.Errorf("skills = %v, want [docker kubernetes postgresql]", got)
	}
}

// TestExtractResumeProfile_CanvaCIDPDF exercises the real upload endpoint (the single path
// both the profile form and the onboarding wizard POST to) with a Canva export whose fonts
// are subset CID TrueType / Identity-H. The old pure-Go parser returned empty text for
// these, so the endpoint answered 400 "scan or image"; via pdftotext it must now yield the
// résumé's skills. Skipped when poppler is absent (mirrors the extractor's own test).
func TestExtractResumeProfile_CanvaCIDPDF(t *testing.T) {
	if _, err := exec.LookPath("pdftotext"); err != nil {
		t.Skip("pdftotext not on PATH; skipping Canva PDF upload test")
	}
	pdf, err := os.ReadFile("../../candidate/resume/testdata/canva_cid_identityh.pdf")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	app, token := resumeApp(t)
	resp := postResumeFile(t, app, "resume.pdf", pdf, token)
	defer resp.Body.Close()
	if resp.StatusCode != fiber.StatusOK {
		t.Fatalf("status = %d, want 200 (Canva CID PDF must extract, not be rejected)", resp.StatusCode)
	}
	if got := decodeSkills(t, resp); len(got) == 0 {
		t.Error("no skills extracted from the Canva résumé; text layer was not decoded")
	}
}

func TestExtractResumeProfile_MalformedPDF(t *testing.T) {
	app, token := resumeApp(t)
	resp := postResumeFile(t, app, "resume.pdf", []byte("this is not a pdf"), token)
	defer resp.Body.Close()
	if resp.StatusCode != fiber.StatusBadRequest {
		t.Errorf("status = %d, want 400", resp.StatusCode)
	}
}
