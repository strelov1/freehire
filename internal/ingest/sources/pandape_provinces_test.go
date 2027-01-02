package sources

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/net/html"

	"github.com/strelov1/freehire/internal/platform/json"
)

// pdTenant is a career site whose pager serves the vacancies of one province, or all of them, and
// stops at its window as the live one does.
type pdTenant struct {
	total     int
	provinces map[string][]int // the vacancies each province lists
	// offered are the provinces the filter names; unlisted ones stay unreachable.
	offered []string
	// refused is the province whose listing does not answer.
	refused string
	// lost leaves that many vacancies out of every listing that states them.
	lost int
	// drafts is the first of the vacancies whose cards carry an empty title; retagged puts every
	// title in another tag.
	drafts   int
	retagged bool
	gets     []string
}

func (f *pdTenant) PostFormJSON(_ context.Context, u string, v url.Values, out any) error {
	if f.refused != "" && v.Get("IdLocation2List") == f.refused {
		return &StatusError{Method: "POST", Code: 500, URL: u}
	}
	page, _ := strconv.Atoi(v.Get("PageNumber"))
	ids := f.provinces[v.Get("IdLocation2List")]
	if !v.Has("IdLocation2List") {
		for id := range f.total {
			ids = append(ids, id)
		}
	}
	stated := len(ids)
	if stated == 0 || page > pandapeMaxPages {
		return json.Unmarshal([]byte(pdNoVacancies), out)
	}
	ids = ids[f.lost:]
	from, to := min((page-1)*pandapePageSize, len(ids)), min(page*pandapePageSize, len(ids))
	var view strings.Builder
	for _, id := range ids[from:to] {
		title := "Repositor"
		if f.drafts > 0 && id >= f.drafts {
			title = ""
		}
		tag := "h3"
		if f.retagged {
			tag = "h4"
		}
		fmt.Fprintf(&view, `<a class="card card-vacancy" href="/Detail/%d"><%s>%s</%[2]s></a>`, id, tag, title)
	}
	body, err := json.Marshal(map[string]any{"view": view.String(), "isLast": to == len(ids), "subtotal": stated})
	if err != nil {
		return err
	}
	return json.Unmarshal(body, out)
}

func (f *pdTenant) GetHTML(_ context.Context, u string) (*html.Node, error) {
	f.gets = append(f.gets, u)
	if !strings.HasSuffix(u, "/Vacancies") {
		return nil, &StatusError{Method: "GET", Code: 500, URL: u}
	}
	var b strings.Builder
	b.WriteString(`<input type="checkbox" value="11" id="cat_11" data-name="Ventas">`)
	for _, p := range f.offered {
		fmt.Fprintf(&b, `<input type="checkbox" value="%s" id="loc2_%s" data-name="P">`, p, p)
	}
	return html.Parse(strings.NewReader(b.String()))
}

func (f *pdTenant) GetHTMLResolved(ctx context.Context, u string) (*html.Node, string, error) {
	root, err := f.GetHTML(ctx, u)
	return root, u, err
}

// list crawls the tenant with every vacancy stored already, so no vacancy page is asked for.
func (f *pdTenant) list() ([]Job, error) {
	s := pandape{domain: pandapeLatam, http: f, limiter: noWait{}, maxNewPerBoard: 1}
	return s.FetchNew(context.Background(), CompanyEntry{Board: "talentfinder"}, func(string) bool { return true })
}

func pdRange(from, to int) []int {
	var ids []int
	for id := from; id < to; id++ {
		ids = append(ids, id)
	}
	return ids
}

// The pager ends at 10,000 vacancies, so a tenant stating more is read by province. A nationwide
// vacancy is in several of them, and one that names no province is in none.
func TestPandapeListsATenantPastThePagerWindowByProvince(t *testing.T) {
	whole := map[string][]int{"3": pdRange(0, 6000), "26": pdRange(5900, 12000), "7": nil}
	jobs, err := (&pdTenant{total: 12001, provinces: whole, offered: []string{"3", "26", "7"}}).list()
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 12000 {
		t.Errorf("listed %d vacancies, want 12000, each once", len(jobs))
	}
	for name, f := range map[string]*pdTenant{
		"a province the filter does not name": {total: 12001, provinces: whole, offered: []string{"3", "7"}},
		"a province past the window":          {total: 12001, provinces: map[string][]int{"3": pdRange(0, 12001)}, offered: []string{"3"}},
		"a small province that fails":         {total: 12001, provinces: whole, offered: []string{"3", "26", "7"}, refused: "7"},
		"no province filter":                  {total: 12001, provinces: whole},
	} {
		if jobs, err := f.list(); err == nil {
			t.Errorf("%s: listed %d vacancies and no error, want a failed crawl", name, len(jobs))
		}
	}
}

// A vacancy taken down during a long walk moves the rest up, and the walk skips one. That must not
// fail the career site, while a whole page missed must.
func TestPandapeWalkMayMissAFewOfAMany(t *testing.T) {
	for _, c := range []struct {
		total, lost int
		whole       bool
	}{{8493, 19, true}, {8493, 20, false}, {500, 5, true}, {500, 6, false}, {99, 1, false}} {
		jobs, err := (&pdTenant{total: c.total, lost: c.lost}).list()
		if (err == nil) != c.whole {
			t.Errorf("%d of %d vacancies missing: listed %d, err %v, want it to pass: %v", c.lost, c.total, len(jobs), err, c.whole)
		}
	}
}

// An employer's empty draft is listed with no title. It is counted, or the walk would fall short of
// the stated total on every run, and there is nothing to store.
func TestPandapeCountsAVacancyWithoutATitle(t *testing.T) {
	f := &pdTenant{total: 7, drafts: 6}
	s := pandape{domain: pandapeBrazil, http: f, limiter: noWait{}, maxNewPerBoard: 300}
	jobs, err := s.FetchNew(context.Background(), CompanyEntry{Board: "desireeconsultoria"}, func(id string) bool { return id != "6" })
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 6 || len(f.gets) != 0 {
		t.Errorf("got %d vacancies and asked for %v, want the six stored ones refreshed and no page read", len(jobs), f.gets)
	}
	if _, err := (&pdTenant{total: 22, drafts: 20}).list(); err != nil {
		t.Errorf("the last page holds only drafts: %v", err)
	}
	if jobs, err := (&pdTenant{total: 1, retagged: true}).list(); err == nil {
		t.Errorf("a title in another tag: listed %d vacancies and no error, want a failed crawl", len(jobs))
	}
}
