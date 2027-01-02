package certifications

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"

	dictcert "github.com/strelov1/freehire/internal/dict/certification"
	"github.com/strelov1/freehire/internal/dict/skilltag"
	"github.com/strelov1/freehire/internal/ingest/sources"
	"github.com/strelov1/freehire/internal/platform/htmltext"
	"github.com/strelov1/freehire/internal/platform/regexp"
)

const msCatalogURL = "https://learn.microsoft.com/api/catalog/?locale=en-us&type=certifications"

// maxSummary bounds the stored summary: the page links to the issuer for the rest.
const maxSummary = 600

// microsoftLearn adapts the Microsoft Learn catalog. The catalog lists retired programmes
// beside current ones and does not say which is which; only a programme's own page does,
// so each one is read.
type microsoftLearn struct{ http Client }

// NewMicrosoftLearn builds the Microsoft Learn adapter.
func NewMicrosoftLearn(c Client) Source { return microsoftLearn{http: c} }

func (microsoftLearn) Provider() string { return "microsoft-learn" }

type msCertification struct {
	UID      string   `json:"uid"`
	Title    string   `json:"title"`
	Subtitle string   `json:"subtitle"`
	URL      string   `json:"url"`
	Type     string   `json:"certification_type"`
	Levels   []string `json:"levels"`
}

// msRetiredTypes are whole families Microsoft has stopped awarding.
var msRetiredTypes = map[string]bool{"mcsa": true, "mcsd": true, "mcse": true, "mta": true}

// msRetired matches the notice on a retired programme's page: "This certification … is/was
// retired", within one sentence, or the Office exams' "certifications were fully retired". A
// date still ahead reads "will be retired" or "will retire" and does not match.
var msRetired = regexp.MustCompile(`This certification[^.]{0,120}?\b(has been|is|are|was) retired|certifications were fully retired`)

// msSuperseded are entries the catalog still lists beside the one that replaced them.
var msSuperseded = map[string]bool{"certification.windows-server-hybrid-administrator": true}

// msAside is a warning or tip box, msList a bullet list; msParagraph is one paragraph.
var (
	msAside     = regexp.MustCompile(`(?s)<div\b.*?</div>`)
	msList      = regexp.MustCompile(`(?s)<(ul|ol)\b.*?</(ul|ol)>`)
	msParagraph = regexp.MustCompile(`(?s)<p>.*?</p>`)
)

func retiredNotice(page string) bool {
	return msRetired.MatchString(strings.Join(strings.Fields(htmltext.ToText(page)), " "))
}

func (s microsoftLearn) Fetch(ctx context.Context) ([]Certification, error) {
	var catalog struct {
		Certifications []msCertification `json:"certifications"`
	}
	if err := s.http.GetJSON(ctx, msCatalogURL, &catalog); err != nil {
		return nil, fmt.Errorf("microsoft-learn: catalog: %w", err)
	}
	var (
		out     []Certification
		unread  []error
		retired int
	)
	for _, c := range catalog.Certifications {
		if msRetiredTypes[c.Type] || msSuperseded[c.UID] || strings.Contains(c.Title, "(Legacy") || strings.Contains(c.Title, "(beta)") {
			continue
		}
		url, _, _ := strings.Cut(c.URL, "?") // the catalog adds a tracking parameter
		page, err := s.http.GetText(ctx, url)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			// A page that does not exist is an answer: the programme is not listed.
			var status *sources.StatusError
			if errors.As(err, &status) && status.Code == http.StatusNotFound {
				continue
			}
			unread = append(unread, fmt.Errorf("%s: %w", c.UID, err))
			continue
		}
		if retiredNotice(page) {
			retired++
			continue
		}
		out = append(out, msToCertification(c, url))
	}
	log.Printf("certifications: microsoft-learn: %d listed, %d retired", len(catalog.Certifications), retired)
	if len(unread) > 0 {
		return out, fmt.Errorf("microsoft-learn: %d pages unread, e.g. %w: %w", len(unread), unread[0], ErrPartial)
	}
	return out, nil
}

func msToCertification(c msCertification, url string) Certification {
	issuer := "Microsoft"
	if strings.HasPrefix(c.Title, "GitHub") {
		issuer = "GitHub"
	}
	body := msAside.ReplaceAllString(c.Subtitle, "")
	return Certification{
		ExternalID: c.UID,
		Slug:       msSlug(c),
		Name:       c.Title,
		Issuer:     issuer,
		Category:   msCategory(c.Title),
		Level:      msLevel(c),
		URL:        url,
		Summary:    summarize(c.Subtitle),
		// The lists name most of the skills, so all of the body is read, not the summary.
		Skills: skilltag.Parse(c.Title + ". " + htmltext.ToText(body)),
	}
}

// msSlug is the dictionary's canonical where it knows the title, else the catalog's own id.
func msSlug(c msCertification) string {
	_, bare, found := strings.Cut(c.Title, "Certified: ")
	if !found {
		bare = c.Title
	}
	if known := dictcert.Canonicalize([]string{bare}); len(known) == 1 {
		return known[0]
	}
	return strings.TrimPrefix(c.UID, "certification.")
}

func msLevel(c msCertification) string {
	// "Word Expert (Microsoft 365 Apps)" names its level before the product.
	title, _, _ := strings.Cut(c.Title, " (")
	switch {
	case strings.Contains(c.Title, "Fundamentals"):
		return LevelFoundational
	case strings.HasSuffix(title, "Expert"):
		return LevelExpert
	case strings.HasSuffix(title, "Associate"):
		return LevelAssociate
	case len(c.Levels) == 1 && c.Levels[0] == "beginner":
		return LevelFoundational
	default:
		return ""
	}
}

// msCategoryWords are checked in order, so "Azure Security Engineer" is security before it
// is cloud.
var msCategoryWords = []struct {
	category string
	words    []string
}{
	{CategoryOther, []string{"office specialist"}},
	{CategorySecurity, []string{"security", "identity", "cybersecurity"}},
	{CategoryDevOps, []string{"devops", "github actions"}},
	{CategoryNetworking, []string{"network"}},
	{CategoryData, []string{"data", "database", "fabric", "power bi", "sql", "machine learning", " ai "}},
	{CategoryCloud, []string{"azure", "microsoft 365", "windows server"}},
}

func msCategory(title string) string {
	t := " " + strings.ToLower(title) + " "
	for _, c := range msCategoryWords {
		for _, w := range c.words {
			if strings.Contains(t, w) {
				return c.category
			}
		}
	}
	return CategoryOther
}

// summarize is the subtitle's opening paragraphs as plain text, in whole sentences, without
// its warning and tip boxes, its lists and the sentences that introduce them.
func summarize(subtitle string) string {
	body := msList.ReplaceAllString(msAside.ReplaceAllString(subtitle, ""), "")
	paragraphs := msParagraph.FindAllString(body, -1)
	if paragraphs == nil {
		paragraphs = []string{body}
	}
	out := ""
	for _, p := range paragraphs {
		text := strings.Join(strings.Fields(htmltext.ToText(p)), " ")
		if intro, ok := strings.CutSuffix(text, ":"); ok {
			text = beforeList(intro, out == "")
		}
		if text == "" {
			continue
		}
		joined := strings.TrimSpace(out + " " + text)
		if len(joined) > maxSummary {
			if out != "" {
				return out
			}
			end := strings.LastIndex(joined[:maxSummary], ". ")
			return joined[:end+1]
		}
		out = joined
	}
	return out
}

// beforeList is what stays of a paragraph that introduces a list: its sentences before the
// introducing one. When that one is the only thing there is to say, it is closed where the
// list began ("… that run on Azure, including" loses the last word).
func beforeList(intro string, nothingElse bool) string {
	if i := strings.LastIndex(intro, ". "); i >= 0 {
		return intro[:i+1]
	}
	if !nothingElse {
		return ""
	}
	for _, tail := range []string{" including", " such as"} {
		if rest, ok := strings.CutSuffix(intro, tail); ok {
			return strings.TrimSuffix(rest, ",") + "."
		}
	}
	return ""
}
