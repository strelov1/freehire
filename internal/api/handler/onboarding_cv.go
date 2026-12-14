package handler

import (
	"context"
	"log"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"

	"github.com/strelov1/freehire/internal/ai/plan"
	"github.com/strelov1/freehire/internal/candidate/atscheck"
	"github.com/strelov1/freehire/internal/candidate/resume"
	"github.com/strelov1/freehire/internal/identity/auth"
	"github.com/strelov1/freehire/internal/platform/llm"
)

// onboardingExtractTimeout bounds the in-request model parse. It stays under nginx's
// default 60 s proxy_read_timeout on /api/, so a slow model degrades the answer to the
// dictionary profile instead of the gateway cutting the request off.
const onboardingExtractTimeout = 45 * time.Second

// onboardingCVResponse is what the CV-first onboarding reads from a CV: the model half and
// the dictionary half together. POST /onboarding/cv/dictionary answers the dictionary half
// alone, in well under a second, so the page can show it while the model is still reading.
type onboardingCVResponse struct {
	onboardingModelRead
	onboardingDictionaryRead
}

// onboardingModelRead is the half a model reads: a short Brief, not a transcription of the
// CV. It is empty (StructuredAvailable false) when the model is unconfigured, failed or ran
// out of time. No contact field is part of the shape, the name is cut to the first name
// (the page greets the visitor, it does not identify them), and the residence goes out
// only as the dictionary's country code — the address span it comes from can be a street
// address in any shape, so no form of its text is sent.
type onboardingModelRead struct {
	StructuredAvailable bool     `json:"structured_available"`
	FirstName           string   `json:"first_name"`
	Headline            string   `json:"headline"`
	Country             string   `json:"country"`
	TotalYears          int      `json:"total_years"`
	Companies           []string `json:"companies"`
}

// onboardingDictionaryRead is the half the dictionaries read with no model: always there.
type onboardingDictionaryRead struct {
	Skills     []string         `json:"skills"`
	Categories []string         `json:"categories"`
	Seniority  string           `json:"seniority,omitempty"`
	Report     *atscheck.Report `json:"report"`
}

// ParseOnboardingCV reads a CV for the CV-first onboarding, signed in or not, and stores
// nothing: no bytes, no fields, no account. The visitor's browser keeps the file and
// hands it to the stored-CV upload once an account exists.
//
// It is the one place an ANONYMOUS visitor gets a model call, and it gets it free — a
// named plan.WithFreeAI exception (internal/ai/plan/AGENTS.md). A guest spends the
// service credential, never the binding: llmkey asked about account 0 would mint a
// credential for an account that does not exist (see search_intent.go). The per-IP
// bound on guests lives in the operations gateway, which owns every request budget.
func (h *resumeHandlers) ParseOnboardingCV(c *fiber.Ctx) error {
	userID, signedIn := auth.UserID(c)
	text, err := onboardingCVText(c, signedIn)
	if err != nil {
		return err
	}
	return c.JSON(fiber.Map{"data": h.onboardingRead(c.UserContext(), userID, signedIn, text)})
}

// ParseOnboardingCVDictionary is the dictionary half of ParseOnboardingCV on its own:
// skills, categories, seniority and the ATS report, with no model call, so it answers in
// the time the PDF takes to read. The onboarding sends the same CV here and to
// ParseOnboardingCV at once and shows this answer first. Stores nothing.
func (h *resumeHandlers) ParseOnboardingCVDictionary(c *fiber.Ctx) error {
	_, signedIn := auth.UserID(c)
	text, err := onboardingCVText(c, signedIn)
	if err != nil {
		return err
	}
	return c.JSON(fiber.Map{"data": onboardingDictionary(text)})
}

// onboardingCVText reads the uploaded PDF or pasted text, refusing an encoded body from a
// guest and a CV with no text.
func onboardingCVText(c *fiber.Ctx, signedIn bool) (string, error) {
	if !signedIn {
		if err := refuseEncodedBody(c); err != nil {
			return "", err
		}
	}
	up, err := readResumeUpload(c)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(up.Text) == "" {
		return "", fiber.NewError(fiber.StatusBadRequest, errResumeNoText)
	}
	return up.Text, nil
}

// onboardingRead is the onboarding's read of CV text, whichever way the text came in.
func (h *resumeHandlers) onboardingRead(ctx context.Context, userID int64, signedIn bool, text string) onboardingCVResponse {
	return onboardingCVResponse{
		onboardingModelRead:      h.onboardingModel(ctx, userID, signedIn, text),
		onboardingDictionaryRead: onboardingDictionary(text),
	}
}

// onboardingDictionary is the dictionary profile and the ATS report of CV text.
func onboardingDictionary(text string) onboardingDictionaryRead {
	profile := resumeProfile(text)
	// The report is scored against the CV's own skills with no role market: the
	// onboarding asks for the role a step later, and the score must not wait on search.
	report := atscheck.Score(text, profile.Skills, nil)
	// With no role market there are no keyword lists; the wire type says arrays, not null.
	if report.StrongKeywords == nil {
		report.StrongKeywords = []string{}
	}
	if report.RecommendedKeywords == nil {
		report.RecommendedKeywords = []string{}
	}
	return onboardingDictionaryRead{
		Skills:     profile.Skills,
		Categories: profile.Categories,
		Seniority:  profile.Seniority,
		Report:     &report,
	}
}

// onboardingModel runs the model's Brief, answering the empty half (and logging, never
// the CV) on anything short of one: no extractor, a credential refusal, a model error or
// the deadline.
func (h *resumeHandlers) onboardingModel(ctx context.Context, userID int64, signedIn bool, text string) onboardingModelRead {
	out := onboardingModelRead{Companies: []string{}}
	if h.structuredExtractor == nil || !h.structuredExtractor.Enabled() {
		return out
	}
	ctx, cancel := context.WithTimeout(plan.WithFreeAI(ctx), onboardingExtractTimeout)
	defer cancel()

	caller := llm.NewCaller("", nil, llm.Feature(tagCVOnboard))
	if signedIn {
		var err error
		if caller, err = h.llm.caller(ctx, userID, llm.Feature(tagCVOnboard)); err != nil {
			log.Printf("onboarding cv: user %d: %v", userID, err)
			return out
		}
	}
	b, err := h.structuredExtractor.As(caller).ExtractBrief(ctx, text)
	if err != nil {
		log.Printf("onboarding cv: user %d: %v", userID, err)
		return out
	}
	out.StructuredAvailable = true
	out.FirstName = b.FirstName
	out.Headline = b.Headline
	out.TotalYears = b.TotalYears
	out.Companies = b.Companies
	if countries, _, _ := resume.DeriveGeography(b.Location); len(countries) > 0 {
		out.Country = countries[0]
	}
	return out
}
