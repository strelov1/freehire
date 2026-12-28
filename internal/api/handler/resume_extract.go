package handler

import (
	"log"
	"strings"

	"github.com/gofiber/fiber/v2"
	"github.com/strelov1/freehire/internal/identity/auth"
)

// ExtractResumeProfile turns an uploaded résumé into skill slugs, a seniority grade and
// categories via the dictionaries (no LLM), and for a signed-in caller merges them into the
// profile (userprofile.MergeResume). It accepts a PDF (multipart field "file") or text
// (JSON {text}), dispatched by Content-Type. For a signed-in caller with S3 configured it also
// stores the résumé, best-effort (a hiccup must not fail extraction); a signed-out caller's
// bytes die with the request. Oversize bodies are rejected by the global BodyLimit (413).
func (h *resumeHandlers) ExtractResumeProfile(c *fiber.Ctx) error {
	userID, signedIn := auth.UserID(c)
	if !signedIn {
		if err := refuseEncodedBody(c); err != nil {
			return err
		}
	}

	up, err := readResumeUpload(c)
	if err != nil {
		return err
	}
	if strings.TrimSpace(up.Text) == "" {
		return fiber.NewError(fiber.StatusBadRequest, errResumeNoText)
	}

	prof := resumeProfile(up.Text)

	// skills and categories are always arrays (possibly empty) so the client can treat
	// them uniformly; seniority is omitted when unresolved so a client never sees a guess.
	data := fiber.Map{"skills": prof.Skills, "categories": prof.Categories}
	if prof.Seniority != "" {
		data["seniority"] = prof.Seniority
	}
	// Every signed-in upload fills the profile from the CV, wherever it was made (the profile
	// page, a direct apply, a referral, the AI search, a CV carried over from /roast), and makes
	// one for an account that has none. Best-effort like the store: `profile` (what was added)
	// is omitted when the merge failed, so the client can tell.
	if signedIn && h.userProfile != nil {
		merged, err := h.userProfile.MergeResume(c.Context(), userID, prof.Categories, prof.Skills, prof.Seniority)
		if err != nil {
			log.Printf("resume: profile merge on extract failed for user %d: %v", userID, err)
		} else {
			data["profile"] = merged
		}
	}
	// Stored after the merge: storing starts the parse, which fills the profile the merge made.
	if signedIn {
		stored := false
		if h.resume.Enabled() {
			// Best-effort: log (never the résumé bytes) and still return the profile.
			if _, err := h.storeCV(c.Context(), userID, up); err != nil {
				log.Printf("resume: store on extract failed for user %d: %v", userID, err)
			} else {
				stored = true
			}
		}
		data["stored"] = stored
	}
	return c.JSON(fiber.Map{"data": data})
}
