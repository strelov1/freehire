package sources

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/strelov1/freehire/internal/platform/regexp"
)

// avito adapts Avito's career site (career.avito.com), a single-company site with no per-tenant
// board id (boardless). The sitemap names every open vacancy by its page,
// /publications/<category>/<uuid>/, and that page shows the text in a frame filled from the site's
// public JSON, which is read here instead.
//
// Until 2026-11-23 the pages were /vacancies/<category>/<number>/ with a JobPosting in them. After
// the move the adapter found no vacancy in the sitemap and called that a success for 40 days, so a
// sitemap without vacancies fails the crawl now.
type avito struct {
	http avitoHTTP
}

// avitoHTTP is the transport avito needs: the sitemaps and the JSON of a vacancy.
type avitoHTTP interface {
	XMLGetter
	JSONGetter
}

const (
	avitoSitemapIndexURL = "https://career.avito.com/sitemap.xml"
	avitoPublicationURL  = "https://careers.avito.ru/service-ats-public-api/aviwork/v1/publications/"
)

// NewAvito builds the Avito adapter over the given HTTP client.
func NewAvito(c avitoHTTP) Source { return avito{http: c} }

func (avito) Provider() string { return "avito" }

// avito is single-company, so its config entries carry no board.
func (avito) Boardless() {}

// avitoPublicationPattern captures the publication id from a vacancy's page. Category and city
// pages (/publications/<word>/) have none.
var avitoPublicationPattern = regexp.MustCompile(`/publications/[^/]+/([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})/?$`)

func avitoPublicationID(loc string) string {
	return firstSubmatch(avitoPublicationPattern, loc)
}

func (a avito) Fetch(ctx context.Context, e CompanyEntry) ([]Job, error) {
	index, err := getSitemap(ctx, a.http, avitoSitemapIndexURL)
	if err != nil {
		return nil, fmt.Errorf("avito: sitemap index: %w", err)
	}
	var pages []string
	for _, sm := range index.Sitemaps {
		part, err := sitemapJobLocs(ctx, a.http, sm.Loc, avitoPublicationID)
		if err != nil {
			return nil, fmt.Errorf("avito: sitemap %s: %w", sm.Loc, err)
		}
		pages = append(pages, part...)
	}
	if len(pages) == 0 {
		return nil, errors.New("avito: the sitemap names no vacancy")
	}

	var read atomic.Int64
	jobs := fetchDetails(pages, defaultDetailWorkers, func(page string) (Job, bool) {
		j, ok, err := a.detail(ctx, e, page)
		if err != nil {
			return unreadableDetail(j.ExternalID, page, e.Company), true
		}
		if ok {
			read.Add(1)
		}
		return j, ok
	})
	// A moved JSON would answer 404 for every vacancy the sitemap still names.
	if read.Load() == 0 {
		return nil, fmt.Errorf("avito: listed %d vacancies and read none of them", len(pages))
	}
	return jobs, nil
}

// avitoPublication is a vacancy in the site's public JSON. It states no posting date: updatedAt
// moves with every edit.
type avitoPublication struct {
	Title  string `json:"title"`
	Status string `json:"status"`
	// Vacancies holds the number the vacancy had in the address of its page before the move. Some
	// publications have none.
	Vacancies []struct {
		ID int64 `json:"id"`
	} `json:"vacancies"`
	Content struct {
		Attributes struct {
			Location         []string `json:"location"`
			WorkFormat       []string `json:"work_format"`
			TeamDescription  string   `json:"team_description"`
			Responsibilities string   `json:"responsibilities"`
			TaskExamples     string   `json:"task_examples"`
			Requirements     string   `json:"requirements"`
			Wishes           string   `json:"wishes"`
			Conditions       string   `json:"conditions"`
		} `json:"attributes"`
	} `json:"content"`
}

// detail reads one vacancy. ok is false when the site says that it is closed. An answer with an
// unknown status or without text is an error: were the JSON to change, every vacancy would
// otherwise read as closed. With an error the Job holds the vacancy's identity alone.
func (a avito) detail(ctx context.Context, e CompanyEntry, page string) (_ Job, ok bool, _ error) {
	id := avitoPublicationID(page)
	var p avitoPublication
	if err := a.http.GetJSON(ctx, avitoPublicationURL+id, &p); err != nil {
		if isGone(err) {
			return Job{}, false, nil
		}
		// The number a posting may be stored under comes with the answer, so this marker does not
		// reach such a row: after two days of failures it closes, and the next read reopens it.
		return Job{ExternalID: id}, false, err
	}
	// The number keeps the identity of the postings stored before the move.
	if len(p.Vacancies) > 0 {
		id = strconv.FormatInt(p.Vacancies[0].ID, 10)
	}
	switch p.Status {
	case "published":
	case "archived":
		return Job{}, false, nil
	default:
		return Job{ExternalID: id}, false, fmt.Errorf("avito: %s has status %q", page, p.Status)
	}
	attr := p.Content.Attributes
	// The headings are the ones the site puts over these sections.
	description := sanitizeHTML(avitoSection("О команде", attr.TeamDescription) +
		avitoSection("Какие задачи вас ждут", attr.Responsibilities) +
		avitoSection("Примеры будущих задач", attr.TaskExamples) +
		avitoSection("Мы ждем, что вы", attr.Requirements) +
		avitoSection("Будет здорово, если вы", attr.Wishes) +
		avitoSection("Работа у нас — это", attr.Conditions))
	if description == "" {
		return Job{ExternalID: id}, false, fmt.Errorf("avito: %s carries no text", page)
	}
	workMode := avitoWorkMode(attr.WorkFormat)
	return Job{
		ExternalID:  id,
		URL:         page,
		Title:       p.Title,
		Company:     e.Company,
		Location:    strings.Join(attr.Location, "; "),
		Description: description,
		Remote:      workMode == "remote",
		WorkMode:    workMode,
		// A remote vacancy names no place; Avito hires in Russia.
		FallbackCountries: []string{"ru"},
	}, true, nil
}

// avitoSection puts the heading over a section that says something. The site keeps an empty one as
// "<p></p>".
func avitoSection(heading, text string) string {
	if !hasVisibleText(text) {
		return ""
	}
	return headedSection(heading, text)
}

// avitoWorkMode maps the formats a vacancy offers, preferring the most remote of them.
func avitoWorkMode(formats []string) string {
	switch {
	case slices.Contains(formats, "Удалённая работа"):
		return "remote"
	case slices.Contains(formats, "Гибрид"):
		return "hybrid"
	case slices.Contains(formats, "Офис"):
		return "onsite"
	}
	return ""
}
