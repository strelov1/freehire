package sources

import (
	"context"
	"errors"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/strelov1/freehire/internal/platform/json"
	"golang.org/x/net/html"
)

// The fixtures are trimmed from live Pandapé responses fetched on 2026-10-23: braspress's and
// abacoconsulting's POST /ListVacancies pages (cards verbatim; braspress's three pages cut to
// five cards and their subtotal rewritten to match, abacoconsulting's single page whole) and
// four vacancy pages (the JobPosting block, the title and the description-to-requirements
// section verbatim). The braspress page's recruiter phone number and e-mail address are
// replaced with placeholders.

const pdBraspress = "https://braspress.pandape.infojobs.com.br"

func pdFixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("testdata/pandape/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// pdNoVacancies is the pager's answer when it has nothing to list, whole (adecco, 2026-12-24).
const pdNoVacancies = `{"view":"\n<div id=\"CardNoResults\" class=\"card card-noresults w-100\" style=\"\"><div class=\"card-body text-center\"><div class=\"card-title fw-600 font-xl\">Sem resultados</div><div class=\"card-subtitle text-gray-500\">Não há vagas</div></div></div>","isLast":true}`

// pdFake serves listing pages by "<url>#<PageNumber>" (a page of another size by
// "<url>#<PageNumber>/<PageSize>") and vacancy pages by URL.
type pdFake struct {
	pages map[string]string
	// mu guards gets, which the detail workers append to concurrently.
	mu   sync.Mutex
	gets []string
}

func (f *pdFake) PostFormJSON(_ context.Context, u string, v url.Values, out any) error {
	key := u + "#" + v.Get("PageNumber")
	if size := v.Get("PageSize"); size != "20" {
		key += "/" + size
	}
	body, ok := f.pages[key]
	if !ok {
		return &StatusError{Method: "POST", Code: 500, URL: u}
	}
	return json.Unmarshal([]byte(body), out)
}

func (f *pdFake) GetHTML(_ context.Context, u string) (*html.Node, error) {
	f.mu.Lock()
	f.gets = append(f.gets, u)
	f.mu.Unlock()
	body, ok := f.pages[u]
	if !ok {
		return nil, &StatusError{Method: "GET", Code: 404, URL: u}
	}
	return html.Parse(strings.NewReader(body))
}

func pdAdapter(f *pdFake) pandape {
	return pandape{domain: pandapeBrazil, http: f, limiter: noWait{}, maxNewPerBoard: pandapeMaxNewPerBoard}
}

func braspressFake(t *testing.T) *pdFake {
	return &pdFake{pages: map[string]string{
		pdBraspress + "/ListVacancies#1": pdFixture(t, "braspress_page1.json"),
		pdBraspress + "/ListVacancies#2": pdFixture(t, "braspress_page2.json"),
		pdBraspress + "/ListVacancies#3": pdFixture(t, "braspress_page3.json"),
		pdBraspress + "/Detail/3861560":  pdFixture(t, "braspress_detail.html"),
	}}
}

func TestPandapeCardsReadTitleAndFacts(t *testing.T) {
	var p pandapePage
	if err := json.Unmarshal([]byte(pdFixture(t, "abaco_page1.json")), &p); err != nil {
		t.Fatal(err)
	}
	cards, err := parsePandapeCards(p.View)
	if err != nil {
		t.Fatal(err)
	}
	if len(cards) != 9 {
		t.Fatalf("cards = %d, want 9", len(cards))
	}
	want := pandapeCard{ID: "3518777", Title: "Consultor(a) SAP MM Sênior", Location: "Todo Brasil", WorkMode: "Home Office", Contract: "Prestador de Serviços (PJ)", Schedule: "Período Integral"}
	if cards[2] != want {
		t.Errorf("card = %+v, want %+v", cards[2], want)
	}
	if cards[3].WorkMode != "Híbrido" {
		t.Errorf("hybrid card = %+v", cards[3])
	}
}

func TestPandapeWalksEveryPageAndHydratesOnlyUnseen(t *testing.T) {
	f := braspressFake(t)
	seen := map[string]bool{"3861588": true, "3663900": true, "2695835": true, "2740389": true}
	jobs, err := pdAdapter(f).FetchNew(context.Background(), CompanyEntry{Board: "braspress", Company: "Braspress"}, func(id string) bool { return seen[id] })
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 5 {
		t.Fatalf("jobs = %d, want 5", len(jobs))
	}
	if len(f.gets) != 1 || f.gets[0] != pdBraspress+"/Detail/3861560" {
		t.Errorf("detail requests = %v, want only the unseen vacancy", f.gets)
	}
	var j Job
	refreshed := 0
	for _, x := range jobs {
		if x.SeenRefresh {
			refreshed++
		} else {
			j = x
		}
	}
	if refreshed != 4 {
		t.Errorf("refreshed = %d, want 4", refreshed)
	}
	if j.Title != "Ajudante de Manutenção Mecânica" || j.Company != "Braspress" || j.Location != "Guarulhos, SP" {
		t.Errorf("job = %+v", j)
	}
	if len(j.Countries) != 1 || j.Countries[0] != "br" || j.FallbackCountries != nil {
		t.Errorf("countries = %v / %v", j.Countries, j.FallbackCountries)
	}
	if j.WorkMode != "onsite" || j.EmploymentType != "full_time" {
		t.Errorf("work mode %q, employment %q", j.WorkMode, j.EmploymentType)
	}
	// The page body keeps the emoji the JobPosting's description writes as "?".
	if !strings.Contains(j.Description, "🚍 Vale Transporte") || !strings.Contains(j.Description, "Requisitos") {
		t.Errorf("description lacks the page body or the requirements: %q", j.Description)
	}
	want := time.Date(2026, 10, 23, 18, 59, 35, 110860200, time.UTC)
	if j.PostedAt == nil || !j.PostedAt.Equal(want) {
		t.Errorf("posted = %v, want %v", j.PostedAt, want)
	}
}

func TestPandapeFailsAShortWalk(t *testing.T) {
	f := braspressFake(t)
	// The first page claims a total the walk never reached.
	f.pages[pdBraspress+"/ListVacancies#1"] = strings.Replace(f.pages[pdBraspress+"/ListVacancies#1"], `"subtotal": 5`, `"subtotal": 6`, 1)
	if _, err := pdAdapter(f).FetchNew(context.Background(), CompanyEntry{Board: "braspress"}, func(string) bool { return true }); err == nil {
		t.Fatal("a walk shorter than the stated total must fail")
	}
}

func TestPandapeFailsALaterPage(t *testing.T) {
	f := braspressFake(t)
	delete(f.pages, pdBraspress+"/ListVacancies#2")
	if _, err := pdAdapter(f).FetchNew(context.Background(), CompanyEntry{Board: "braspress"}, func(string) bool { return true }); err == nil {
		t.Fatal("a failed later page must fail the crawl")
	}
}

// For minutes at a time the pager says "no vacancies" for a page in the middle of a listing, and
// serves the same rows at another page size. That must neither end the walk nor fail it.
func TestPandapeReadsAHoleInTheListingAsTwoHalves(t *testing.T) {
	f := braspressFake(t)
	list := pdBraspress + "/ListVacancies#"
	f.pages[list+"3/10"], f.pages[list+"4/10"] = f.pages[list+"2"], pdNoVacancies
	f.pages[list+"2"] = pdNoVacancies
	jobs, err := pdAdapter(f).FetchNew(context.Background(), CompanyEntry{Board: "braspress"}, func(string) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 5 {
		t.Errorf("jobs = %d, want the whole listing of 5", len(jobs))
	}
}

// "No vacancies" at every page size before the stated total is reached is still a short walk.
func TestPandapeFailsAWalkThatEndsOnNoVacancies(t *testing.T) {
	f := braspressFake(t)
	list := pdBraspress + "/ListVacancies#"
	f.pages[list+"2"], f.pages[list+"3/10"], f.pages[list+"4/10"] = pdNoVacancies, pdNoVacancies, pdNoVacancies
	if jobs, err := pdAdapter(f).FetchNew(context.Background(), CompanyEntry{Board: "braspress"}, func(string) bool { return true }); err == nil {
		t.Fatalf("got %d jobs and no error, want a failed crawl", len(jobs))
	}
}

func TestPandapeUnknownTenantIsBoardGone(t *testing.T) {
	f := &pdFake{pages: map[string]string{}}
	g := pandape{domain: pandapeBrazil, http: notFoundPoster{f}, limiter: noWait{}, maxNewPerBoard: 1}
	_, err := g.FetchNew(context.Background(), CompanyEntry{Board: "nosuchtenant"}, func(string) bool { return false })
	if !errors.Is(err, ErrBoardGone) {
		t.Fatalf("err = %v, want ErrBoardGone", err)
	}
}

type notFoundPoster struct{ *pdFake }

func (notFoundPoster) PostFormJSON(_ context.Context, u string, _ url.Values, _ any) error {
	return &StatusError{Method: "POST", Code: 404, URL: u}
}

func TestPandapeBoundsHydrationPerBoard(t *testing.T) {
	f := braspressFake(t)
	g := pdAdapter(f)
	g.maxNewPerBoard = 1
	// Two unseen vacancies in listing order (3861560, then 3663900); the bound takes the first.
	unseen := map[string]bool{"3861560": true, "3663900": true}
	jobs, err := g.FetchNew(context.Background(), CompanyEntry{Board: "braspress"}, func(id string) bool { return !unseen[id] })
	if err != nil {
		t.Fatal(err)
	}
	if len(f.gets) != 1 || f.gets[0] != pdBraspress+"/Detail/3861560" {
		t.Errorf("detail requests = %v, want only the first unseen vacancy", f.gets)
	}
	// The vacancy past the bound is not yielded at all, so nothing is stored for it yet.
	if len(jobs) != 4 {
		t.Errorf("jobs = %d, want 1 hydrated + 3 refreshed", len(jobs))
	}
}

func TestPandapeFailsWhenNoNewVacancyIsRead(t *testing.T) {
	f := braspressFake(t)
	delete(f.pages, pdBraspress+"/Detail/3861560")
	if _, err := pdAdapter(f).FetchNew(context.Background(), CompanyEntry{Board: "braspress"}, func(id string) bool { return id != "3861560" }); err == nil {
		t.Fatal("listing new vacancies and reading none must fail")
	}
}

func TestPandapeRemoteAndContractFromCard(t *testing.T) {
	root, err := html.Parse(strings.NewReader(pdFixture(t, "abaco_detail_homeoffice.html")))
	if err != nil {
		t.Fatal(err)
	}
	c := pandapeCard{ID: "3518777", Title: "Consultor(a) SAP MM Sênior", Location: "Todo Brasil", WorkMode: "Home Office", Contract: "Prestador de Serviços (PJ)"}
	j, ok := pandapeBrazil.job(root, c, "https://abacoconsulting.pandape.infojobs.com.br/Detail/3518777", CompanyEntry{Company: "Ábaco Consulting"})
	if !ok {
		t.Fatal("not read")
	}
	if j.WorkMode != "remote" || !j.Remote || j.EmploymentType != "contract" || j.Location != "Todo Brasil" {
		t.Errorf("job = %+v", j)
	}
	if len(j.Countries) != 1 || j.Countries[0] != "br" {
		t.Errorf("countries = %v", j.Countries)
	}
}

func TestPandapeSalaryFromJobPosting(t *testing.T) {
	root, err := html.Parse(strings.NewReader(pdFixture(t, "randstad_detail_salary.html")))
	if err != nil {
		t.Fatal(err)
	}
	c := pandapeCard{ID: "3721298", Title: "Project Buyer (Comprador de Projeto)", Contract: "Efetivo – CLT", WorkMode: "Presencial"}
	j, ok := pandapeBrazil.job(root, c, "https://randstad-brasil.pandape.infojobs.com.br/Detail/3721298", CompanyEntry{Company: "Randstad"})
	if !ok {
		t.Fatal("not read")
	}
	if j.SalaryMin == nil || *j.SalaryMin != 5000 || j.SalaryMax == nil || *j.SalaryMax != 5500 || j.SalaryCurrency != "BRL" || j.SalaryPeriod != "month" {
		t.Errorf("salary = %v-%v %s/%s", j.SalaryMin, j.SalaryMax, j.SalaryCurrency, j.SalaryPeriod)
	}
	if j.Location != "Campina Grande do Sul, PR" || j.EmploymentType != "full_time" {
		t.Errorf("job = %+v", j)
	}
}

// The Latin-American fixtures are trimmed from live pages fetched on 2026-10-24: avos-tech's
// first POST /ListVacancies page (four cards verbatim, subtotal and isLast rewritten to match)
// and three vacancy pages (the analytics props, the JobPosting when there is one, and the
// description-to-requirements section verbatim) — avos-tech's QA engineer (Chile, hybrid,
// salary), its .Net developer (a page with no JobPosting at all) and a NetCall call-centre job
// (Peru, remote, soles).

const pdAvos = "https://avos-tech.pandape.computrabajo.com"

func TestPandapeLatamReadsTheCardsCountryAndCurrency(t *testing.T) {
	f := &pdFake{pages: map[string]string{
		pdAvos + "/ListVacancies#1": pdFixture(t, "latam_avostech_page1.json"),
		pdAvos + "/Detail/13939966": pdFixture(t, "latam_avostech_detail_hybrid.html"),
		pdAvos + "/Detail/13936438": pdFixture(t, "latam_avostech_detail_noposting.html"),
	}}
	g := pandape{domain: pandapeLatam, http: f, limiter: noWait{}, maxNewPerBoard: pandapeMaxNewPerBoard}
	if g.Provider() != "pandapelatam" {
		t.Fatalf("provider = %q", g.Provider())
	}
	stored := map[string]bool{"13939861": true, "13938181": true}
	jobs, err := g.FetchNew(context.Background(), CompanyEntry{Board: "avos-tech", Company: "Avos Tech"}, func(id string) bool { return stored[id] })
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]Job{}
	for _, j := range jobs {
		byID[j.ExternalID] = j
	}
	if len(byID) != 4 {
		t.Fatalf("jobs = %d, want 4", len(byID))
	}
	qa := byID["13939966"]
	// The JobPosting says "Santiago Centr", BR, BRL and partial-time; none of it is read.
	if qa.Title != "QA engineer" || qa.Location != "Santiago Centro" || qa.WorkMode != "hybrid" || qa.EmploymentType != "full_time" {
		t.Errorf("qa = %+v", qa)
	}
	if len(qa.Countries) != 1 || qa.Countries[0] != "cl" || qa.FallbackCountries != nil {
		t.Errorf("countries = %v / %v", qa.Countries, qa.FallbackCountries)
	}
	if qa.SalaryMin == nil || *qa.SalaryMin != 1000000 || *qa.SalaryMax != 1800000 || qa.SalaryCurrency != "CLP" || qa.SalaryPeriod != "month" {
		t.Errorf("salary = %v-%v %s/%s", qa.SalaryMin, qa.SalaryMax, qa.SalaryCurrency, qa.SalaryPeriod)
	}
	if qa.PostedAt == nil || !strings.Contains(qa.Description, "Postman") || !strings.Contains(qa.Description, "Valorado") {
		t.Errorf("posted %v, description %q", qa.PostedAt, qa.Description)
	}
	// A vacancy page without a JobPosting is still a vacancy page here.
	net := byID["13936438"]
	if net.Title != "Desarrollador .Net Semi Senior" || !net.Remote || net.WorkMode != "remote" || net.Description == "" || net.PostedAt != nil {
		t.Errorf("no-JobPosting vacancy = %+v", net)
	}
	if len(net.Countries) != 1 || net.Countries[0] != "cl" {
		t.Errorf("no-JobPosting countries = %v", net.Countries)
	}
	if !byID["13939861"].SeenRefresh || !byID["13938181"].SeenRefresh {
		t.Errorf("stored vacancies not refreshed: %+v", byID)
	}
}

func TestPandapeLatamPeruPaysInSoles(t *testing.T) {
	root, err := html.Parse(strings.NewReader(pdFixture(t, "latam_netcall_detail_remote.html")))
	if err != nil {
		t.Fatal(err)
	}
	c := pandapeCard{ID: "13989554", Title: "Asesores para entel", Location: "Ayacucho", WorkMode: "Remoto",
		Contract: "Contrato por Inicio o Incremento de Actividad", Schedule: "Tiempo completo", Salary: "S/ 1,230 - S/ 2,000"}
	j, ok := pandapeLatam.job(root, c, "https://netcall.pandape.computrabajo.com/Detail/13989554", CompanyEntry{Company: "NetCall"})
	if !ok {
		t.Fatal("not read")
	}
	if len(j.Countries) != 1 || j.Countries[0] != "pe" || j.Location != "Ayacucho" || !j.Remote || j.EmploymentType != "full_time" {
		t.Errorf("job = %+v", j)
	}
	if j.SalaryMin == nil || *j.SalaryMin != 1230 || *j.SalaryMax != 2000 || j.SalaryCurrency != "PEN" {
		t.Errorf("salary = %v-%v %s", j.SalaryMin, j.SalaryMax, j.SalaryCurrency)
	}
	// A card whose salary is not written in the country's own currency states no currency we
	// can name, so the salary is dropped rather than recorded in soles.
	c.Salary = "US$ 1,230 - US$ 2,000"
	if j, _ := pandapeLatam.job(root, c, "x", CompanyEntry{}); j.SalaryMin != nil || j.SalaryCurrency != "" {
		t.Errorf("a dollar salary in Peru = %v %s, want none", j.SalaryMin, j.SalaryCurrency)
	}
}

func TestPandapeLatamEmploymentType(t *testing.T) {
	cases := []struct{ contract, schedule, want string }{
		{"Contrato indefinido", "Tiempo Completo", "full_time"},
		{"Contrato a plazo fijo", "Jornada de 42 horas semanales", "full_time"},
		{"Contrato a término fijo", "Jornada de 30 horas semanales", ""},
		{"Contrato de Obra o labor", "Jornada part time", "part_time"},
		{"Contrato indefinido", "Por Horas", "part_time"},
		{"Contrato civil por prestación de servicios", "Tiempo completo", "contract"},
		{"Contrato de aprendizaje", "Trabajo a turnos", ""},
	}
	for _, c := range cases {
		if got := pandapeLatamEmploymentType(c.contract, c.schedule); got != c.want {
			t.Errorf("(%q, %q) = %q, want %q", c.contract, c.schedule, got, c.want)
		}
	}
}

func TestPandapeBrazilRejectsAnUnidentifiedPageWithoutJobPosting(t *testing.T) {
	root, err := html.Parse(strings.NewReader(pdFixture(t, "latam_avostech_detail_noposting.html")))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := pandapeBrazil.job(root, pandapeCard{ID: "1", Title: "x"}, "x", CompanyEntry{}); ok {
		t.Error("a page with no JobPosting or matching vacancy identity must not be read as a Brazilian vacancy")
	}
}

func TestPandapeHydratesBrazilianPageWithoutJobPosting(t *testing.T) {
	f := braspressFake(t)
	f.pages[pdBraspress+"/Detail/3861560"] = pdFixture(t, "brazil_detail_no_jobposting.html")
	jobs, err := pdAdapter(f).FetchNew(context.Background(), CompanyEntry{Board: "braspress", Company: "Braspress"}, func(id string) bool {
		return id != "3861560"
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 5 {
		t.Fatalf("jobs = %d, want one hydrated vacancy and four refreshes", len(jobs))
	}
	j := jobs[0]
	if j.SeenRefresh || j.ExternalID != "3861560" || j.Title != "Ajudante de Manutenção Mecânica" || j.Company != "Braspress" || j.Location != "Guarulhos - SP" {
		t.Errorf("hydrated vacancy lost listing fields: %+v", j)
	}
	if !strings.Contains(j.Description, "Maintain equipment") || !strings.Contains(j.Description, "Secondary education") {
		t.Errorf("description lost the page's body or requirements: %q", j.Description)
	}
	if len(j.FallbackCountries) != 1 || j.FallbackCountries[0] != "br" || j.WorkMode != "onsite" {
		t.Errorf("listing work mode or Brazilian fallback missing: %+v", j)
	}
	if j.PostedAt != nil || j.SalaryMin != nil || j.SalaryMax != nil || j.EmploymentType != "" {
		t.Errorf("invented absent structured fields: %+v", j)
	}
}

func TestPandapeBrazilWithoutJobPostingRequiresIdentityAndBody(t *testing.T) {
	page := pdFixture(t, "brazil_detail_no_jobposting.html")
	for _, tc := range []struct {
		name string
		page string
	}{
		{"different vacancy", strings.Replace(page, `value="3861560"`, `value="999"`, 1)},
		{"missing identity", strings.Replace(page, `id="HdnIdVacancy"`, `id="other"`, 1)},
		{"visible identity", strings.Replace(page, `type="hidden"`, `type="text"`, 1)},
		{"missing description", strings.Replace(page, `id="description"`, `id="other"`, 1)},
		{"missing body", strings.Replace(page, `class="order-1"`, `class="other"`, 1)},
		{"empty body", strings.Replace(page, "Maintain equipment and follow safety procedures.", " ", 1)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, err := html.Parse(strings.NewReader(tc.page))
			if err != nil {
				t.Fatal(err)
			}
			if _, ok := pandapeBrazil.job(root, pandapeCard{ID: "3861560", Title: "Maintenance Assistant"}, "x", CompanyEntry{}); ok {
				t.Fatal("accepted a page without matching identity and a real vacancy body")
			}
		})
	}
}

func TestPandapeBrazilDiscardsUndecodableStructuredFields(t *testing.T) {
	page := strings.Replace(pdFixture(t, "brazil_detail_no_jobposting.html"), "<body>", `<body>
<script type="application/ld+json">{"@type":"JobPosting","datePosted":"2026-10-23T15:59:35.1108602","baseSalary":{"value":{"minValue":"invalid"}}}</script>`, 1)
	root, err := html.Parse(strings.NewReader(page))
	if err != nil {
		t.Fatal(err)
	}
	j, ok := pandapeBrazil.job(root, pandapeCard{ID: "3861560", Title: "Maintenance Assistant"}, "x", CompanyEntry{})
	if !ok {
		t.Fatal("a matching vacancy with a real body should survive undecodable JSON-LD")
	}
	if j.PostedAt != nil || j.SalaryMin != nil || j.SalaryMax != nil {
		t.Errorf("used partially decoded structured fields: %+v", j)
	}
}

func TestPandapeFailsATenantPastThePagerWindow(t *testing.T) {
	f := braspressFake(t)
	f.pages[pdBraspress+"/ListVacancies#1"] = strings.Replace(f.pages[pdBraspress+"/ListVacancies#1"], `"subtotal": 5`, `"subtotal": 55483`, 1)
	_, err := pdAdapter(f).FetchNew(context.Background(), CompanyEntry{Board: "braspress"}, func(string) bool { return true })
	if err == nil || !strings.Contains(err.Error(), "window") {
		t.Fatalf("err = %v, want the pager-window refusal", err)
	}
}

func TestPandapeAnalyticsCountryIsUnescaped(t *testing.T) {
	root, err := html.Parse(strings.NewReader(`<html><head><script>
    window.dataLayerProps = {};
            window.dataLayerProps.country = 'Espa&#xF1;a';
</script></head></html>`))
	if err != nil {
		t.Fatal(err)
	}
	if got := pandapeAnalyticsCountry(root); got != "España" {
		t.Errorf("country = %q, want España", got)
	}
}

// The three Argentine vacancy pages were fetched from ManpowerGroup's and Hanaq's tenants on
// 2026-10-28 (dataLayerProps and JobPosting verbatim, the description cut). Each card's salary
// is the page's own wallet text, verbatim; none of them, nor anything else on the page, names a
// currency other than the portal's "$".
func TestPandapeLatamDropsASalaryNoArgentineJobPays(t *testing.T) {
	cases := []struct {
		fixture, id, wallet string
		wantMin, wantMax    int // 0: no salary
	}{
		// A full-time warehouse job, Monday to Saturday, at 2,000-3,000 ARS a month: three
		// hundredths of the median the tenants state. Probably dollars or an hourly rate, but the
		// page says neither, so nothing is stored rather than either guess.
		{"latam_manpower_detail_ars_too_low.html", "13774922", "2.000 $ a 3.000 $ (Mensual bruto)", 0, 0},
		// A senior mining engineer at "111.111 $": the form's filler, not a figure.
		{"latam_hanaq_detail_placeholder.html", "13074439", "111.111 $ (Mensual bruto)", 0, 0},
		{"latam_manpower_detail_ars.html", "13376070", "1.000.000 $ a 1.200.000 $ (Mensual bruto)", 1000000, 1200000},
	}
	for _, tc := range cases {
		root, err := html.Parse(strings.NewReader(pdFixture(t, tc.fixture)))
		if err != nil {
			t.Fatal(err)
		}
		j, ok := pandapeLatam.job(root, pandapeCard{ID: tc.id, Title: "x", Salary: tc.wallet}, "x", CompanyEntry{})
		if !ok || len(j.Countries) != 1 || j.Countries[0] != "ar" {
			t.Fatalf("%s: ok=%v countries=%v", tc.id, ok, j.Countries)
		}
		if tc.wantMin == 0 {
			if j.SalaryMin != nil || j.SalaryMax != nil || j.SalaryCurrency != "" || j.SalaryPeriod != "" {
				t.Errorf("%s: salary = %v-%v %s/%s, want none", tc.id, j.SalaryMin, j.SalaryMax, j.SalaryCurrency, j.SalaryPeriod)
			}
			continue
		}
		if j.SalaryMin == nil || *j.SalaryMin != tc.wantMin || *j.SalaryMax != tc.wantMax || j.SalaryCurrency != "ARS" || j.SalaryPeriod != "month" {
			t.Errorf("%s: salary = %v-%v %s/%s", tc.id, j.SalaryMin, j.SalaryMax, j.SalaryCurrency, j.SalaryPeriod)
		}
	}
}

// The monthly bounds below are values stored for open pandapelatam postings on 2026-10-28.
func TestPandapeLatamSalaryIsPlausible(t *testing.T) {
	cases := []struct {
		country, period string
		min, max        int
		want            bool
	}{
		{"ar", "month", 680000, 1000000, true},
		{"ar", "month", 2000, 3000, false},      // 133 such rows
		{"ar", "month", 2000, 6100000, false},   // a junk bound beside a real one still marks a junk range
		{"ar", "month", 45000, 45000, true},     // low, but within a twentieth of the median
		{"ar", "month", 11111, 11111, false},    // filler
		{"ar", "month", 600000, 2222222, false}, // filler in either bound
		{"ar", "month", 22221, 22222, false},
		{"cl", "month", 999999, 1000000, true}, // "up to a million": a run of nines is a price, not filler
		{"cl", "month", 200000, 200000, true},  // Chile's part-time postings
		{"cl", "month", 11111111, 11111111, false},
		{"pe", "month", 615, 615, true}, // half of Peru's 1,230 minimum, a part-time wage
		{"mx", "month", 2290, 2290, true},
		{"mx", "month", 2, 2788, false},
		{"co", "month", 1, 2, false},
		{"co", "month", 296000, 296000, true},
		{"uy", "month", 15000, 15000, true},
		{"br", "month", 1000, 2000, false}, // no measured floor: never vouched for
		// Every stored salary is monthly, so no other period has a floor; filler is still filler.
		{"ar", "hour", 2000, 3000, true},
		{"ar", "hour", 11111, 11111, false},
	}
	for _, tc := range cases {
		if got := pandapeLatamSalaryPlausible(tc.country, tc.period, tc.min, tc.max); got != tc.want {
			t.Errorf("%s %s %d-%d = %v, want %v", tc.country, tc.period, tc.min, tc.max, got, tc.want)
		}
	}
}
