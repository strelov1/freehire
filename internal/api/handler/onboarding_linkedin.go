package handler

import (
	"context"
	"errors"
	"log"
	"strings"

	"github.com/gofiber/fiber/v2"

	"github.com/strelov1/freehire/internal/candidate/linkedinprofile"
	"github.com/strelov1/freehire/internal/identity/auth"
)

// linkedInProfileReader reads a public LinkedIn profile into CV text (linkedinprofile.Fetcher).
type linkedInProfileReader interface {
	Fetch(ctx context.Context, profileURL string) (string, error)
}

// onboardingLinkedInRequest is the body of POST /onboarding/linkedin.
type onboardingLinkedInRequest struct {
	URL string `json:"url"`
}

// onboardingLinkedInResponse is the CV read plus the profile as CV text. The visitor's browser
// keeps the text, as it keeps an uploaded PDF, and stores it as the account's CV once an
// account exists. The text is what LinkedIn shows any signed-out visitor of the profile.
type onboardingLinkedInResponse struct {
	onboardingCVResponse
	CVText string `json:"cv_text"`
}

// ParseOnboardingLinkedIn is ParseOnboardingCV over a public LinkedIn profile: it reads the
// profile at the given address through the Scrapling tier and parses the result as a CV,
// storing nothing. Open to guests like the CV read (the same plan.WithFreeAI exception); the
// gateway bounds every caller per address, since each read also spends the proxy.
func (h *resumeHandlers) ParseOnboardingLinkedIn(c *fiber.Ctx) error {
	if h.linkedIn == nil {
		return fiber.NewError(fiber.StatusNotImplemented, "LinkedIn import is not available")
	}
	userID, signedIn := auth.UserID(c)
	if !signedIn {
		if err := refuseEncodedBody(c); err != nil {
			return err
		}
	}
	var in onboardingLinkedInRequest
	if err := c.BodyParser(&in); err != nil {
		return fiber.NewError(fiber.StatusBadRequest, "invalid request body")
	}
	profileURL, err := linkedinprofile.ProfileURL(in.URL)
	if err != nil {
		return fiber.NewError(fiber.StatusBadRequest, "Paste a LinkedIn profile link, like linkedin.com/in/your-name.")
	}
	text, err := h.linkedIn.Fetch(c.UserContext(), profileURL)
	switch {
	case errors.Is(err, linkedinprofile.ErrUnavailable):
		return fiber.NewError(fiber.StatusUnprocessableEntity,
			"We couldn't open that profile. Check the link, and that the profile is visible to everyone in LinkedIn's public profile settings.")
	case err != nil:
		// The address names a person: the log keeps the failure, not whose profile it was.
		log.Printf("onboarding linkedin: %s", strings.ReplaceAll(err.Error(), profileURL, "<profile>"))
		return fiber.NewError(fiber.StatusBadGateway, "LinkedIn didn't answer. Try again in a minute, or upload your CV as a PDF.")
	case strings.TrimSpace(text) == "":
		return fiber.NewError(fiber.StatusUnprocessableEntity, errResumeNoText)
	}
	return c.JSON(fiber.Map{"data": onboardingLinkedInResponse{
		onboardingCVResponse: h.onboardingRead(c.UserContext(), userID, signedIn, text),
		CVText:               text,
	}})
}
