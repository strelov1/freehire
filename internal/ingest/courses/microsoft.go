package courses

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/strelov1/freehire/internal/dict/certification"
)

// microsoft adapts the Microsoft Learn catalog API: self-paced learning paths and
// instructor-led courses, each list whole in one response.
type microsoft struct{ http JSONGetter }

func newMicrosoft(c JSONGetter) Source { return microsoft{http: c} }

func (microsoft) Provider() string { return "microsoft-learn" }

const microsoftCatalog = "https://learn.microsoft.com/api/catalog/?locale=en-us&type="

type microsoftItem struct {
	UID               string   `json:"uid"`
	Title             string   `json:"title"`
	Summary           string   `json:"summary"`
	URL               string   `json:"url"`
	IconURL           string   `json:"icon_url"`
	Levels            []string `json:"levels"`
	DurationInMinutes float64  `json:"duration_in_minutes"`
	DurationInHours   float64  `json:"duration_in_hours"`
}

func (s microsoft) Fetch(ctx context.Context) ([]Course, error) {
	var catalog struct {
		LearningPaths []microsoftItem `json:"learningPaths"`
		Courses       []microsoftItem `json:"courses"`
	}
	if err := s.http.GetJSON(ctx, microsoftCatalog+"courses,learningPaths", &catalog); err != nil {
		return nil, fmt.Errorf("microsoft-learn: catalog: %w", err)
	}
	// One list gone missing would leave enough of the other to pass for the whole.
	if len(catalog.LearningPaths) == 0 || len(catalog.Courses) == 0 {
		return nil, fmt.Errorf("microsoft-learn: catalog: %d learning paths, %d courses",
			len(catalog.LearningPaths), len(catalog.Courses))
	}
	certs, err := s.certifications(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Course, 0, len(catalog.LearningPaths)+len(catalog.Courses))
	free := true
	add := func(items []microsoftItem, isFree *bool) {
		for _, it := range items {
			if it.UID == "" || it.Title == "" || it.URL == "" {
				continue
			}
			c := it.toCourse()
			// A learning path is free to read on Learn; the catalog prices no course.
			c.IsFree = isFree
			c.Certifications = append(c.Certifications, certs[it.UID]...)
			slices.Sort(c.Certifications)
			c.Certifications = slices.Compact(c.Certifications)
			out = append(out, c)
		}
	}
	add(catalog.LearningPaths, &free)
	add(catalog.Courses, nil)
	return out, nil
}

// certifications maps a learning path or course uid to the certifications Microsoft links
// it to: through a certification's study guide, through one of the exams it lists, or
// through an exam the dictionary knows by its code, since the catalog lists no exams for
// most certifications. A failed read fails the source, so that it never wipes the links
// already stored.
func (s microsoft) certifications(ctx context.Context) (map[string][]string, error) {
	type ref struct {
		UID string `json:"uid"`
	}
	var resp struct {
		Certifications []struct {
			Title      string   `json:"title"`
			Exams      []string `json:"exams"`
			StudyGuide []ref    `json:"study_guide"`
		} `json:"certifications"`
		Exams []struct {
			UID        string   `json:"uid"`
			Courses    []string `json:"courses"`
			StudyGuide []ref    `json:"study_guide"`
		} `json:"exams"`
	}
	if err := s.http.GetJSON(ctx, microsoftCatalog+"certifications,exams", &resp); err != nil {
		return nil, fmt.Errorf("microsoft-learn: certifications: %w", err)
	}
	if len(resp.Certifications) == 0 || len(resp.Exams) == 0 {
		return nil, fmt.Errorf("microsoft-learn: certifications: %d certifications, %d exams",
			len(resp.Certifications), len(resp.Exams))
	}
	out := map[string][]string{}
	link := func(slugs, uids []string) {
		for _, uid := range uids {
			out[uid] = append(out[uid], slugs...)
		}
	}
	byExam := map[string][]string{}
	for _, e := range resp.Exams {
		uids := slices.Clone(e.Courses)
		for _, r := range e.StudyGuide {
			uids = append(uids, r.UID)
		}
		byExam[e.UID] = uids
		code := strings.ToUpper(strings.TrimPrefix(e.UID, "exam."))
		if slug, ok := certification.ForExam(code); ok {
			link([]string{slug}, uids)
		}
	}
	for _, cert := range resp.Certifications {
		// The dictionary spells a Microsoft credential with or without the vendor prefix.
		slugs := certification.CanonicalizeListed([]string{cert.Title, strings.TrimPrefix(cert.Title, "Microsoft Certified: ")})
		if len(slugs) == 0 {
			continue
		}
		var uids []string
		for _, r := range cert.StudyGuide {
			uids = append(uids, r.UID)
		}
		for _, exam := range cert.Exams {
			uids = append(uids, byExam[exam]...)
		}
		link(slugs, uids)
	}
	return out, nil
}

func (it microsoftItem) toCourse() Course {
	// The API appends its own campaign parameter to every link.
	url, _, _ := strings.Cut(it.URL, "?")
	c := Course{
		ExternalID:   it.UID,
		Title:        it.Title,
		Organization: "Microsoft",
		URL:          url,
		Level:        entryLevel(it.Levels),
		Language:     "en",
		ImageURL:     it.IconURL,
	}
	if it.DurationInHours > 0 {
		c.DurationHours = hours(it.DurationInHours)
	} else {
		c.DurationHours = hours(it.DurationInMinutes / 60)
	}
	c.describe(it.Summary)
	return c
}

// entryLevel is the lowest level a course is tagged with: where one can start it.
func entryLevel(levels []string) string {
	for _, l := range []string{LevelBeginner, LevelIntermediate, LevelAdvanced} {
		if slices.Contains(levels, l) {
			return l
		}
	}
	return ""
}
