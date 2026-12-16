package handler

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/go-faster/jx"
	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/strelov1/freehire/internal/platform/json"

	"github.com/strelov1/freehire/internal/api/apigen"
	"github.com/strelov1/freehire/internal/candidate/experience"
	"github.com/strelov1/freehire/internal/candidate/resume"
	"github.com/strelov1/freehire/internal/candidate/resumeextract"
	"github.com/strelov1/freehire/internal/identity/auth"
	"github.com/strelov1/freehire/internal/identity/userprofile"
)

// The profile as one portable JSON document: the job-search preferences, the profile text
// (headline, summary, education, languages, certifications, years) and the experience bank.
// An export can be loaded back whole or in parts: any subset of sections, any subset of
// places and achievements, in as many calls as it takes.
//
// Contacts (name, email, phone, links) are not part of it: the profile read keeps them away
// from agents, and this document is read and written by agents.

const (
	profileDocumentFormat  = "freehire.profile"
	profileDocumentVersion = "1"

	sectionProfile    = "profile"
	sectionAbout      = "about"
	sectionExperience = "experience"

	// One import call carries at most this much of the bank; a bigger one is split by the
	// caller, which the additive import makes safe.
	maxImportEmployments = 300
	maxImportAtoms       = 3000

	profileImportSourceRef = "profile-import"
)

var profileSections = []string{sectionProfile, sectionAbout, sectionExperience}

// profileDocument is the wire shape of an export, and what an import reads. A section left
// out of an import is left alone.
type profileDocument struct {
	Format     string             `json:"format"`
	Version    json.RawMessage    `json:"version,omitempty"`
	ExportedAt *time.Time         `json:"exported_at,omitempty"`
	Profile    *profileSection    `json:"profile,omitempty"`
	About      *aboutSection      `json:"about,omitempty"`
	Experience *experienceSection `json:"experience,omitempty"`
}

// profileSection is the saved job-search preferences. On import a list that is absent or
// null keeps the stored one and a list that is sent replaces it, `[]` clearing it.
// location_preferences: absent keeps, null clears, an object replaces.
type profileSection struct {
	Specializations     []string        `json:"specializations"`
	Skills              []string        `json:"skills"`
	Seniorities         []string        `json:"seniorities"`
	ExcludedSkills      []string        `json:"excluded_skills"`
	ExcludedSources     []string        `json:"excluded_sources"`
	ExcludedCompanies   []string        `json:"excluded_companies"`
	JobLanguages        []string        `json:"job_languages"`
	Titles              []string        `json:"titles"`
	LocationPreferences json.RawMessage `json:"location_preferences,omitempty"`
}

// aboutSection is the profile's own text. Same rule: absent or null keeps, sent replaces, so
// "" and [] are a clear.
type aboutSection struct {
	Headline       *string                   `json:"headline,omitempty"`
	Summary        *string                   `json:"summary,omitempty"`
	TotalYears     *int                      `json:"total_years,omitempty"`
	Languages      []string                  `json:"languages"`
	Certifications []string                  `json:"certifications"`
	Education      []resumeextract.Education `json:"education"`
}

// experienceSection is the bank. Each place is the bank's own employment shape (company for
// a job, name for a project) plus its achievements; ids are not exported, since an import
// matches places on (company, role) and achievements on their claim.
type experienceSection struct {
	Employments []exportedEmployment `json:"employments"`
	Unplaced    []exportedAtom       `json:"unplaced"`
}

type exportedEmployment struct {
	Employment   experience.Employment
	Achievements []exportedAtom
}

type exportedAtom struct {
	Claim   string   `json:"claim"`
	Context string   `json:"context,omitempty"`
	Metrics []string `json:"metrics,omitempty"`
	Skills  []string `json:"skills,omitempty"`
	// Provenance is exported so the standing travels with the claim. On import it can only
	// lower standing (see experience.Store.Restore), never raise it.
	Provenance experience.Provenance `json:"provenance,omitempty"`
}

// MarshalJSON flattens the place and adds its achievements, without the place's id.
func (e exportedEmployment) MarshalJSON() ([]byte, error) {
	place, err := jsonObject(e.Employment)
	if err != nil {
		return nil, err
	}
	delete(place, "id")
	achievements := e.Achievements
	if achievements == nil {
		achievements = []exportedAtom{}
	}
	place["achievements"] = achievements
	return json.Marshal(place)
}

// UnmarshalJSON reads the place through the bank's own decoder (kind-aware labels, period
// dates) and the achievements beside it.
func (e *exportedEmployment) UnmarshalJSON(data []byte) error {
	if err := json.Unmarshal(data, &e.Employment); err != nil {
		return err
	}
	var rest struct {
		Achievements []exportedAtom `json:"achievements"`
	}
	if err := json.Unmarshal(data, &rest); err != nil {
		return err
	}
	e.Employment.ID = uuid.Nil
	e.Achievements = rest.Achievements
	return nil
}

// experienceTransfer is what the transfer needs from the bank (*experience.Store).
type experienceTransfer interface {
	ListEmployments(ctx context.Context, userID int64) ([]experience.Employment, error)
	ListAtoms(ctx context.Context, userID int64) ([]experience.Atom, error)
	Restore(ctx context.Context, userID int64, entries []experience.RestoreEntry, author experience.Author, sourceRef string) (experience.ImportResult, error)
}

// profileTransferHandlers serve GET /me/profile/export and POST /me/profile/import.
type profileTransferHandlers struct {
	profile *profileHandlers
	bank    experienceTransfer
	now     func() time.Time
}

func newProfileTransferHandlers(profile *profileHandlers, bank experienceTransfer) *profileTransferHandlers {
	return &profileTransferHandlers{profile: profile, bank: bank, now: time.Now}
}

func (h *profileTransferHandlers) register(api fiber.Router, mw middleware, contract fiber.Handler) {
	// Both take a full-scope key, as the MCP tools over them do (update_profile and the bank
	// writes already reach a key). The import never deletes from the bank and never raises an
	// achievement's standing, and it touches no credential, email or contact.
	api.Get("/me/profile/export", mw.key, contract)
	api.Post("/me/profile/import", mw.key, contract)
}

// ExportProfile returns the caller's profile document. sections (comma-separated) narrows it.
func (h *profileTransferHandlers) ExportProfile(ctx context.Context, params apigen.ExportProfileParams) (*apigen.ExportProfileOK, error) {
	userID, err := requireUserIDFromContext(ctx)
	if err != nil {
		return nil, err
	}
	sections, err := parseProfileSections(params.Sections.Or(""))
	if err != nil {
		return nil, err
	}
	doc, err := h.export(ctx, userID, sections)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		return nil, err
	}
	return &apigen.ExportProfileOK{Data: raw}, nil
}

// parseProfileSections reads the sections filter; empty means every section.
func parseProfileSections(raw string) (map[string]bool, error) {
	out := map[string]bool{}
	for part := range strings.SplitSeq(raw, ",") {
		s := strings.ToLower(strings.TrimSpace(part))
		if s == "" {
			continue
		}
		if !slices.Contains(profileSections, s) {
			return nil, fiber.NewError(fiber.StatusBadRequest, fmt.Sprintf(
				"unknown section %q: use %s", s, strings.Join(profileSections, ", ")))
		}
		out[s] = true
	}
	if len(out) == 0 {
		for _, s := range profileSections {
			out[s] = true
		}
	}
	return out, nil
}

func (h *profileTransferHandlers) export(ctx context.Context, userID int64, sections map[string]bool) (profileDocument, error) {
	at := h.now().UTC()
	doc := profileDocument{Format: profileDocumentFormat, Version: json.RawMessage(profileDocumentVersion), ExportedAt: &at}
	if sections[sectionProfile] {
		p, err := h.profile.userProfile.Get(ctx, userID)
		switch {
		case err == nil:
			doc.Profile = profileSectionOf(p)
		case !errors.Is(err, userprofile.ErrNotFound):
			return doc, err
		}
	}
	if sections[sectionAbout] {
		about, err := h.aboutOf(ctx, userID)
		if err != nil {
			return doc, err
		}
		doc.About = about
	}
	if sections[sectionExperience] {
		bank, err := h.exportBank(ctx, userID)
		if err != nil {
			return doc, err
		}
		doc.Experience = bank
	}
	return doc, nil
}

func profileSectionOf(p userprofile.Profile) *profileSection {
	or := func(v []string) []string {
		if v == nil {
			return []string{}
		}
		return v
	}
	out := &profileSection{
		Specializations: or(p.Specializations), Skills: or(p.Skills), Seniorities: or(p.Seniorities),
		ExcludedSkills: or(p.ExcludedSkills), ExcludedSources: or(p.ExcludedSources),
		ExcludedCompanies: or(p.ExcludedCompanies), JobLanguages: or(p.JobLanguages),
		Titles: or(p.Titles), LocationPreferences: json.RawMessage("null"),
	}
	if len(p.LocationPreferences) > 0 {
		out.LocationPreferences = p.LocationPreferences
	}
	return out
}

// aboutOf reads the current CV text and applies the candidate's own edits. A cleared
// field is exported empty so restoring the document clears it again. A read failure
// fails the export so it cannot return an incomplete backup as a successful result.
func (h *profileTransferHandlers) aboutOf(ctx context.Context, userID int64) (*aboutSection, error) {
	if h.profile.resume == nil {
		return nil, nil
	}
	cv, current, err := h.profile.resume.Structured(ctx, userID)
	if err != nil {
		return nil, err
	}
	if !current {
		cv = resumeextract.Structured{}
	}
	owned, err := h.profile.resume.CandidateOwned(ctx, userID)
	if err != nil {
		return nil, err
	}
	owned.ApplyBody(&cv)

	out := &aboutSection{Languages: cv.Languages, Certifications: cv.Certifications, Education: cv.Education}
	if cv.Headline != "" {
		out.Headline = &cv.Headline
	}
	if cv.Summary != "" {
		out.Summary = &cv.Summary
	}
	if owned.TotalYearsSet || cv.TotalYears > 0 {
		out.TotalYears = &cv.TotalYears
	}
	keepClears(out, owned)
	if out.Headline == nil && out.Summary == nil && out.TotalYears == nil &&
		out.Languages == nil && out.Certifications == nil && out.Education == nil {
		return nil, nil
	}
	return out, nil
}

// keepClears turns the fields the candidate explicitly emptied into empty values.
func keepClears(out *aboutSection, owned resume.Owned) {
	if out.Headline == nil && owned.HeadlineSet {
		out.Headline = new(string)
	}
	if out.Summary == nil && owned.SummarySet {
		out.Summary = new(string)
	}
	if len(out.Languages) == 0 && owned.LanguagesSet {
		out.Languages = []string{}
	}
	if len(out.Certifications) == 0 && owned.CertificationsSet {
		out.Certifications = []string{}
	}
	if len(out.Education) == 0 && owned.EducationSet {
		out.Education = []resumeextract.Education{}
	}
}

func (h *profileTransferHandlers) exportBank(ctx context.Context, userID int64) (*experienceSection, error) {
	employments, err := h.bank.ListEmployments(ctx, userID)
	if err != nil {
		return nil, err
	}
	atoms, err := h.bank.ListAtoms(ctx, userID)
	if err != nil {
		return nil, err
	}
	index := make(map[uuid.UUID]int, len(employments))
	out := &experienceSection{Employments: make([]exportedEmployment, 0, len(employments)), Unplaced: []exportedAtom{}}
	for i, e := range employments {
		index[e.ID] = i
		out.Employments = append(out.Employments, exportedEmployment{Employment: e, Achievements: []exportedAtom{}})
	}
	for _, a := range atoms {
		ea := exportedAtom{Claim: a.Claim, Context: a.Context, Metrics: a.Metrics, Skills: a.Skills, Provenance: a.Provenance}
		// An achievement whose place is gone is exported as unplaced, never dropped.
		if a.EmploymentID != nil {
			if i, ok := index[*a.EmploymentID]; ok {
				out.Employments[i].Achievements = append(out.Employments[i].Achievements, ea)
				continue
			}
		}
		out.Unplaced = append(out.Unplaced, ea)
	}
	return out, nil
}

// profileImportReport says what each section did. A section can fail on its own (the three
// live in separate stores), so the report names what landed and what did not.
type profileImportReport struct {
	Imported []string          `json:"imported"`
	Failed   map[string]string `json:"failed,omitempty"`
	// NotInDictionary are wanted or excluded skills the skill dictionary does not resolve,
	// so they were not saved.
	NotInDictionary []string                  `json:"not_in_dictionary,omitempty"`
	Truncated       []string                  `json:"truncated,omitempty"`
	Experience      *experienceImportCounters `json:"experience,omitempty"`
}

type experienceImportCounters struct {
	EmploymentsCreated int `json:"employments_created"`
	EmploymentsMatched int `json:"employments_matched"`
	AtomsCreated       int `json:"achievements_created"`
	AtomsSkipped       int `json:"achievements_skipped"`
}

func (c *experienceImportCounters) wroteAny() bool {
	return c != nil && c.EmploymentsCreated+c.EmploymentsMatched+c.AtomsCreated > 0
}

// ImportProfile loads a profile document, or any part of it. See importDocument.
func (h *profileTransferHandlers) ImportProfile(ctx context.Context, req jx.Raw) (*apigen.ImportProfileOK, error) {
	userID, err := requireUserIDFromContext(ctx)
	if err != nil {
		return nil, err
	}
	var doc profileDocument
	if err := decodeBody(req, &doc); err != nil {
		return nil, err
	}
	report, err := h.importDocument(ctx, userID, doc)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(report)
	if err != nil {
		return nil, err
	}
	return &apigen.ImportProfileOK{Data: raw}, nil
}

// importDocument applies the sections the document carries. Preferences and text replace
// the fields that are sent; the bank is additive (places matched on company and role, blanks
// filled; achievements matched on the claim, duplicates skipped; nothing deleted), so a big
// bank can arrive in several calls and a repeated call changes nothing.
func (h *profileTransferHandlers) importDocument(ctx context.Context, userID int64, doc profileDocument) (profileImportReport, error) {
	if err := validateProfileDocument(doc); err != nil {
		return profileImportReport{}, err
	}
	report := profileImportReport{Imported: []string{}}
	fail := func(section string, err error) error {
		if report.Failed == nil {
			report.Failed = map[string]string{}
		}
		report.Failed[section] = callerErrorText(err)
		return err
	}
	var firstErr error
	var wrotePreferences bool
	// The bank goes first: each new achievement folds its skills into the search profile,
	// and a profile.skills the document sends must have the last word.
	if doc.Experience != nil {
		res, err := h.bank.Restore(ctx, userID, restoreEntries(*doc.Experience), importAuthor(ctx), profileImportSourceRef)
		report.Experience = &experienceImportCounters{
			EmploymentsCreated: res.EmploymentsCreated, EmploymentsMatched: res.EmploymentsFilled,
			AtomsCreated: res.AtomsCreated, AtomsSkipped: res.AtomsSkipped,
		}
		if err != nil {
			firstErr = cmp.Or(firstErr, fail(sectionExperience, experienceError(err)))
		} else {
			report.Imported = append(report.Imported, sectionExperience)
		}
	}
	if doc.Profile != nil {
		unknown, wrote, err := h.importPreferences(ctx, userID, *doc.Profile)
		wrotePreferences = wrote
		report.NotInDictionary = unknown
		if err != nil {
			firstErr = cmp.Or(firstErr, fail(sectionProfile, err))
		} else {
			report.Imported = append(report.Imported, sectionProfile)
		}
	}
	if doc.About != nil {
		if truncated, err := h.importAbout(ctx, userID, *doc.About); err != nil {
			firstErr = cmp.Or(firstErr, fail(sectionAbout, err))
		} else {
			report.Imported = append(report.Imported, sectionAbout)
			report.Truncated = truncated
		}
	}
	// Preserve the report if any writes landed, including partially written sections.
	if len(report.Imported) == 0 && !wrotePreferences && !report.Experience.wroteAny() && firstErr != nil {
		return profileImportReport{}, firstErr
	}
	return report, nil
}

// importAuthor names who asserts the imported achievements. Only the candidate's own session
// is the candidate; a key or an MCP agent is not (a body or a label naming itself is no
// evidence), so through those doors everything lands agent_inferred until the candidate
// confirms it.
func importAuthor(ctx context.Context) experience.Author {
	if auth.ViaAPIKeyFromContext(ctx) {
		return experience.AuthorAgent
	}
	return experience.AuthorCandidate
}

func validateProfileDocument(doc profileDocument) error {
	if doc.Format != "" && doc.Format != profileDocumentFormat {
		return fiber.NewError(fiber.StatusBadRequest, fmt.Sprintf("format must be %q", profileDocumentFormat))
	}
	if len(doc.Version) > 0 && string(doc.Version) != profileDocumentVersion {
		return fiber.NewError(fiber.StatusBadRequest, fmt.Sprintf("version must be %s", profileDocumentVersion))
	}
	if doc.Profile == nil && doc.About == nil && doc.Experience == nil {
		return fiber.NewError(fiber.StatusBadRequest, "nothing to import: send at least one of profile, about, experience")
	}
	if doc.Experience != nil {
		atoms := len(doc.Experience.Unplaced)
		for _, e := range doc.Experience.Employments {
			atoms += len(e.Achievements)
		}
		if len(doc.Experience.Employments) > maxImportEmployments || atoms > maxImportAtoms {
			return fiber.NewError(fiber.StatusRequestEntityTooLarge, fmt.Sprintf(
				"one import takes at most %d places and %d achievements; split the experience section into several calls",
				maxImportEmployments, maxImportAtoms))
		}
	}
	return nil
}

func restoreEntries(s experienceSection) []experience.RestoreEntry {
	out := make([]experience.RestoreEntry, 0, len(s.Employments)+1)
	toAtoms := func(in []exportedAtom) []experience.Atom {
		atoms := make([]experience.Atom, 0, len(in))
		for _, a := range in {
			atoms = append(atoms, experience.Atom{Claim: a.Claim, Context: a.Context, Metrics: a.Metrics, Skills: a.Skills, Provenance: a.Provenance})
		}
		return atoms
	}
	for _, e := range s.Employments {
		out = append(out, experience.RestoreEntry{Employment: e.Employment, Atoms: toAtoms(e.Achievements)})
	}
	if len(s.Unplaced) > 0 {
		out = append(out, experience.RestoreEntry{Atoms: toAtoms(s.Unplaced)})
	}
	return out
}

// importPreferences is the guarded read-modify-write of the preferences row, then the
// excluded-companies list and the followed titles, which have writers of their own.
func (h *profileTransferHandlers) importPreferences(ctx context.Context, userID int64, in profileSection) ([]string, bool, error) {
	if h.profile == nil || h.profile.userProfile == nil {
		return nil, false, unavailable("the saved profile")
	}
	// The excluded companies are written one by one after the row; checking the whole list
	// first keeps a refused list from leaving the stored one half replaced.
	var companies []string
	if in.ExcludedCompanies != nil {
		var err error
		if companies, err = userprofile.NormalizeExcludedCompanies(in.ExcludedCompanies); err != nil {
			return nil, false, profileError(err)
		}
	}
	if in.Titles != nil {
		if _, err := userprofile.NormalizeTitles(in.Titles); err != nil {
			return nil, false, profileError(err)
		}
	}
	var unknown []string
	var err error
	for attempt := 1; ; attempt++ {
		unknown, err = h.importPreferencesOnce(ctx, userID, in)
		if !errors.Is(err, userprofile.ErrConflict) || attempt == updateProfileAttempts {
			break
		}
	}
	if err != nil {
		return nil, false, err
	}
	if in.ExcludedCompanies != nil {
		if err := h.replaceExcludedCompanies(ctx, userID, companies); err != nil {
			return unknown, true, err
		}
	}
	if in.Titles != nil {
		if _, err := h.profile.userProfile.SetTitles(ctx, userID, in.Titles); err != nil {
			return unknown, true, profileError(err)
		}
	}
	return unknown, true, nil
}

func (h *profileTransferHandlers) importPreferencesOnce(ctx context.Context, userID int64, in profileSection) ([]string, error) {
	svc := h.profile.userProfile
	cur, err := svc.Get(ctx, userID)
	if err != nil && !errors.Is(err, userprofile.ErrNotFound) {
		return nil, err
	}
	var loc *userprofile.LocationPreferences
	switch raw := in.LocationPreferences; {
	case len(raw) == 0:
		if len(cur.LocationPreferences) > 0 {
			loc = &userprofile.LocationPreferences{}
			if err := json.Unmarshal(cur.LocationPreferences, loc); err != nil {
				return nil, err
			}
		}
	case string(raw) != "null":
		loc = &userprofile.LocationPreferences{}
		if err := json.Unmarshal(raw, loc); err != nil {
			return nil, fiber.NewError(fiber.StatusBadRequest, "location_preferences is not a location block")
		}
	}

	var unknown []string
	skills, excluded := cur.Skills, cur.ExcludedSkills
	if in.Skills != nil {
		skills = dictionarySkills(in.Skills, &unknown)
	}
	if in.ExcludedSkills != nil {
		excluded = dictionarySkills(in.ExcludedSkills, &unknown)
	}
	specs, levels, languages, sources := pick(in.Specializations, cur.Specializations),
		pick(in.Seniorities, cur.Seniorities), pick(in.JobLanguages, cur.JobLanguages),
		pick(in.ExcludedSources, cur.ExcludedSources)
	if cur.UpdatedAt == nil {
		_, err = svc.CreateIfAbsent(ctx, userID, specs, skills, levels, excluded, sources, loc, languages...)
	} else {
		_, err = svc.SaveIfUnchanged(ctx, userID, *cur.UpdatedAt, specs, skills, levels, excluded, sources, loc, languages...)
	}
	if errors.Is(err, userprofile.ErrConflict) {
		return nil, err
	}
	if err != nil {
		return nil, profileError(err)
	}
	return unknown, nil
}

// replaceExcludedCompanies makes the stored list equal to want (already normalized) through
// the list's own idempotent writers.
func (h *profileTransferHandlers) replaceExcludedCompanies(ctx context.Context, userID int64, want []string) error {
	svc := h.profile.userProfile
	cur, err := svc.Get(ctx, userID)
	if err != nil {
		return profileError(err)
	}
	for _, slug := range cur.ExcludedCompanies {
		if !slices.Contains(want, slug) {
			if _, err := svc.UnexcludeCompany(ctx, userID, slug); err != nil {
				return profileError(err)
			}
		}
	}
	for _, slug := range want {
		if slices.Contains(cur.ExcludedCompanies, slug) {
			continue
		}
		if _, err := svc.ExcludeCompany(ctx, userID, slug); err != nil {
			return profileError(err)
		}
	}
	return nil
}

// importAbout writes the sent text fields into the candidate's owned block, the same store
// the profile page and update_profile write, so a later CV upload does not overwrite them.
func (h *profileTransferHandlers) importAbout(ctx context.Context, userID int64, in aboutSection) ([]string, error) {
	if h.profile == nil || h.profile.resume == nil {
		return nil, unavailable("the profile text")
	}
	owned, err := h.profile.resume.CandidateOwned(ctx, userID)
	if err != nil {
		return nil, err
	}
	if in.Headline != nil {
		owned.Headline, owned.HeadlineSet = *in.Headline, true
	}
	if in.Summary != nil {
		owned.Summary, owned.SummarySet = *in.Summary, true
	}
	if in.TotalYears != nil {
		owned.TotalYears, owned.TotalYearsSet = *in.TotalYears, true
	}
	if in.Languages != nil {
		owned.Languages, owned.LanguagesSet = in.Languages, true
	}
	if in.Certifications != nil {
		owned.Certifications, owned.CertificationsSet = in.Certifications, true
	}
	if in.Education != nil {
		owned.Education, owned.EducationSet = in.Education, true
	}
	saved, err := h.profile.resume.SetCandidateOwned(ctx, userID, owned)
	if err != nil {
		return nil, err
	}
	var truncated []string
	if in.Headline != nil && saved.Headline != strings.TrimSpace(*in.Headline) {
		truncated = append(truncated, "headline")
	}
	if in.Summary != nil && saved.Summary != strings.TrimSpace(*in.Summary) {
		truncated = append(truncated, "summary")
	}
	return truncated, nil
}
