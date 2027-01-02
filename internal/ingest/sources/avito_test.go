package sources

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"
)

const (
	avitoDesigner = "https://career.avito.com/publications/dizayn/5ed64d8a-219c-40aa-a745-cb1e6220e7c8/"
	avitoGo       = "https://career.avito.com/publications/razrabotka/d62f2c1a-769e-4ff6-977e-39040e76b043/"
)

var avitoEntry = CompanyEntry{Company: "Avito", Provider: "avito"}

// avitoSite serves career.avito.com's sitemaps: one of plain pages and one that names the given
// vacancies among category and city pages.
func avitoSite(vacancies ...string) *routedHTTP {
	return (&routedHTTP{}).
		route("career.avito.com/sitemap.xml", sitemapIndexXML("https://career.avito.com/sitemap-iblock-9.xml", "https://career.avito.com/sitemap-iblock-29.xml")).
		route("sitemap-iblock-9.xml", urlsetXML("https://career.avito.com/directions/ux/")).
		route("sitemap-iblock-29.xml", urlsetXML(append(vacancies, "https://career.avito.com/publications/razrabotka/")...))
}

// avitoJSON is the part of a publication the adapter reads; vacancies and attributes are JSON.
func avitoJSON(title, status, vacancies, attributes string) string {
	return `{"title":"` + title + `","status":"` + status + `","expiresAt":null,"updatedAt":"2026-12-04T10:00:00Z",` +
		`"vacancies":` + vacancies + `,"content":{"attributes":` + attributes + `}}`
}

func TestAvitoPublicationID(t *testing.T) {
	const id = "5ed64d8a-219c-40aa-a745-cb1e6220e7c8"
	for loc, want := range map[string]string{
		avitoDesigner:                                        id,
		strings.TrimSuffix(avitoDesigner, "/"):               id,
		"https://career.avito.com/publications/":             "",
		"https://career.avito.com/teams/auto/":               "",
		"https://career.avito.com/publications/ux/":          "",
		"https://career.avito.com/vacancies/prodazhi/19548/": "",
	} {
		if got := avitoPublicationID(loc); got != want {
			t.Errorf("avitoPublicationID(%q) = %q, want %q", loc, got, want)
		}
	}
}

func TestAvitoReadsVacanciesFromThePublicJSON(t *testing.T) {
	site := avitoSite(avitoDesigner, avitoGo).
		route("publications/5ed64d8a", avitoJSON("Старший дизайнер", "published", `[{"id":20824}]`, `{
			"location":["Москва","Санкт-Петербург"],"work_format":["Офис","Гибрид"],
			"team_description":"<p>Команда Fashion</p>","responsibilities":"<ul><li>развивать продукт</li></ul>",
			"requirements":"<p>опыт от 5 лет<script>alert(1)</script></p>","conditions":"<p>ДМС</p>"}`)).
		route("publications/d62f2c1a", avitoJSON("Go-разработчик", "published", `[]`, `{
			"work_format":["Гибрид","Удалённая работа"],"responsibilities":"<p>писать на Go</p>","task_examples":"<p></p>",
			"wishes":"<p>знаете Kafka</p>"}`))

	jobs, err := NewAvito(site).Fetch(context.Background(), avitoEntry)
	if err != nil || len(jobs) != 2 {
		t.Fatalf("Fetch() = %d jobs, %v; want 2", len(jobs), err)
	}
	byID := jobsByID(jobs)

	// A vacancy published before the move keeps the number it is stored under.
	designer := byID["20824"]
	if designer.Title != "Старший дизайнер" || designer.URL != avitoDesigner || designer.Company != "Avito" ||
		designer.Location != "Москва; Санкт-Петербург" || designer.WorkMode != "hybrid" || designer.Remote {
		t.Errorf("designer = %+v", designer)
	}
	want := "<h3>О команде</h3><p>Команда Fashion</p><h3>Какие задачи вас ждут</h3><ul><li>развивать продукт</li></ul>" +
		"<h3>Мы ждем, что вы</h3><p>опыт от 5 лет</p><h3>Работа у нас — это</h3><p>ДМС</p>"
	if designer.Description != want {
		t.Errorf("Description = %q, want %q", designer.Description, want)
	}

	// One without a number goes by its publication id, and one without a place is still in Russia.
	dev := byID["d62f2c1a-769e-4ff6-977e-39040e76b043"]
	if dev.Location != "" || dev.WorkMode != "remote" || !dev.Remote || !slices.Equal(dev.FallbackCountries, []string{"ru"}) {
		t.Errorf("dev = %+v", dev)
	}
	// Its examples hold markup alone, so they get no heading.
	want = "<h3>Какие задачи вас ждут</h3><p>писать на Go</p><h3>Будет здорово, если вы</h3><p>знаете Kafka</p>"
	if dev.Description != want {
		t.Errorf("Description = %q, want %q", dev.Description, want)
	}
}

// Only the site's own word closes a vacancy. An answer that cannot be read leaves a marker, so the
// stored posting is not taken for gone. The marker names the posting as it is stored: by its old
// number when the answer states one.
func TestAvitoTellsAClosedVacancyFromAnUnreadableOne(t *testing.T) {
	const uuid = "d62f2c1a-769e-4ff6-977e-39040e76b043"
	other := avitoJSON("Аналитик", "published", `[{"id":1}]`, `{"responsibilities":"<p>считать</p>"}`)
	for name, c := range map[string]struct {
		answer string
		code   int
		marker string
	}{
		"archived":             {answer: avitoJSON("Go", "archived", `[{"id":7}]`, `{}`)},
		"404":                  {code: http.StatusNotFound},
		"500":                  {code: http.StatusInternalServerError, marker: uuid},
		"another shape":        {answer: `{"publication":{}}`, marker: uuid},
		"an unknown status":    {answer: avitoJSON("Go", "paused", `[{"id":7}]`, `{"wishes":"<p>Kafka</p>"}`), marker: "7"},
		"no text":              {answer: avitoJSON("Go", "published", `[{"id":7}]`, `{"wishes":" "}`), marker: "7"},
		"markup alone":         {answer: avitoJSON("Go", "published", `[{"id":7}]`, `{"wishes":"<p></p>"}`), marker: "7"},
		"a non-breaking space": {answer: avitoJSON("Go", "published", `[]`, `{"wishes":"<p>&nbsp;</p>"}`), marker: uuid},
	} {
		site := avitoSite(avitoDesigner, avitoGo).route("publications/5ed64d8a", other)
		if c.code != 0 {
			site.routeErr("publications/d62f2c1a", &StatusError{Code: c.code})
		} else {
			site.route("publications/d62f2c1a", c.answer)
		}
		jobs, err := NewAvito(site).Fetch(context.Background(), avitoEntry)
		if err != nil {
			t.Errorf("%s: Fetch() error = %v", name, err)
			continue
		}
		var marker string
		for _, j := range unreadableMarkers(jobs) {
			marker += j.ExternalID
		}
		if marker != c.marker {
			t.Errorf("%s: marker = %q, want %q", name, marker, c.marker)
		}
		if want := 1 + len(unreadableMarkers(jobs)); len(jobs) != want || jobsByID(jobs)["1"].Title != "Аналитик" {
			t.Errorf("%s: jobs = %+v, want the other vacancy kept", name, jobs)
		}
	}
}

// The site moved its vacancies once, and a month of empty crawls passed for success.
func TestAvitoFailsWhenItReadsNothing(t *testing.T) {
	down := &StatusError{Code: http.StatusInternalServerError}
	for name, site := range map[string]*routedHTTP{
		"no index":                     (&routedHTTP{}).routeErr("sitemap", down),
		"a sitemap is not served":      (&routedHTTP{}).routeErr("sitemap-iblock-29.xml", down).route("career.avito.com/sitemap.xml", sitemapIndexXML("https://career.avito.com/sitemap-iblock-29.xml")),
		"the sitemap names no vacancy": avitoSite("https://career.avito.com/vacancies/prodazhi/19548/"),
		"no vacancy can be read":       avitoSite(avitoGo).routeErr("publications/", down),
		"every vacancy answers 404":    avitoSite(avitoGo, avitoDesigner).routeErr("publications/", &StatusError{Code: http.StatusNotFound}),
	} {
		if jobs, err := NewAvito(site).Fetch(context.Background(), avitoEntry); err == nil {
			t.Errorf("%s: Fetch() = %+v, want an error", name, jobs)
		}
	}
}

func TestAvitoWorkModePrefersTheMostRemoteFormat(t *testing.T) {
	for want, formats := range map[string][]string{
		"remote": {"Гибрид", "Удалённая работа", "Офис"},
		"hybrid": {"Офис", "Гибрид"},
		"onsite": {"Офис"},
		"":       {"Вахта"},
	} {
		if got := avitoWorkMode(formats); got != want {
			t.Errorf("avitoWorkMode(%q) = %q, want %q", formats, got, want)
		}
	}
}
