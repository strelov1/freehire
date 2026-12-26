package handler

import (
	"context"
	"log"
	"time"

	"github.com/strelov1/freehire/internal/candidate/experience"
	"github.com/strelov1/freehire/internal/candidate/resumeextract"
	"github.com/strelov1/freehire/internal/candidate/talentnetwork"
	classifydict "github.com/strelov1/freehire/internal/dict/classify"
)

// experienceBank is what the résumé surfaces need from the experience bank: the upload
// feeds it, and the status read serves the work history back.
type experienceBank interface {
	Import(ctx context.Context, userID int64, entries []experience.ImportEntry, sourceRef string) (experience.ImportResult, error)
	// SeedHistory keeps jobs and projects apart for the Profile / CV-seed shape.
	SeedHistory(ctx context.Context, userID int64) (experience.SeedHistory, error)
}

// importExperience banks the work history of a freshly-extracted résumé. Best-effort: an
// unconfigured bank, no work history, or a failing import is logged (never the CV text) and
// swallowed, leaving the upload and the structured résumé untouched.
func (h *resumeHandlers) importExperience(ctx context.Context, userID int64, st resumeextract.Structured, sourceRef string) {
	if h.bank == nil {
		return
	}
	entries := experience.EntriesFromResume(st)
	if len(entries) == 0 {
		return
	}
	result, err := h.bank.Import(ctx, userID, entries, sourceRef)
	if err != nil {
		log.Printf("experience import: user %d: %v", userID, err)
		return
	}
	log.Printf("experience import: user %d: %d employments created, %d filled, %d atoms created, %d already banked",
		userID, result.EmploymentsCreated, result.EmploymentsFilled, result.AtomsCreated, result.AtomsSkipped)
}

// recentTitles is how many of the latest job titles may name the candidate's role.
const recentTitles = 3

// profileFillTimeout keeps a profile write that has to wait from spending the time the parse still
// needs to be stored.
const profileFillTimeout = 5 * time.Second

// fillProfileFromTitles names the role and level of a profile that still states no role from what
// the CV's parse found. The upload itself reads them from the first lines of the document only
// (resumeHeadline), and a CV that opens with a name and a summary names no role there. The latest
// title that names a role speaks for the candidate; earlier careers are not added to it. The level
// is the latest title's own, even when an older one named the role: that grade can be years old.
//
// It runs before the parse is stored: storing marks it done, and a page waiting for that reads the
// profile next. The parse of a CV that a newer upload replaced names nothing. Best-effort like the
// import.
func (h *resumeHandlers) fillProfileFromTitles(ctx context.Context, userID int64, st resumeextract.Structured, uploadedAt time.Time) {
	if h.userProfile == nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, profileFillTimeout)
	defer cancel()
	current, err := h.resume.UploadedAt(ctx, userID)
	if err != nil {
		log.Printf("resume: profile fill from job titles: user %d: %v", userID, err)
		return
	}
	if current == nil || !current.Equal(uploadedAt) {
		return
	}
	titles := talentnetwork.RecentTitles(st, recentTitles)
	for _, title := range titles {
		categories := classifydict.Categories(title)
		if len(categories) == 0 {
			continue
		}
		filled, err := h.userProfile.FillFromTitle(ctx, userID, categories, classifydict.Parse(titles[0]).Seniority)
		if err != nil {
			log.Printf("resume: profile fill from job titles: user %d: %v", userID, err)
		} else if filled {
			log.Printf("resume: profile fill from job titles: user %d: %v", userID, categories)
		}
		return
	}
}
