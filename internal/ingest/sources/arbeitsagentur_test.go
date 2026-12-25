package sources

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/strelov1/freehire/internal/platform/json"
)

// arbeitsagenturFake routes search calls by their page param and detail calls by the base64
// referenznummer suffix of the URL, so a single fake drives both stages (paginated JSON search +
// per-posting JSON detail).
type arbeitsagenturFake struct {
	searchByPage map[int]string    // page -> search JSON body ("" => empty page)
	searchErr    map[int]bool      // page -> search fetch returns an error
	detailByRef  map[string]string // refnr -> detail JSON body ("" => empty detail)
	detailErr    map[string]bool   // refnr -> detail fetch returns an error
	// mu guards the fields below: the detail workers call this fake concurrently.
	mu          sync.Mutex
	gotHeaders  map[string]string
	searchPages []int      // pages requested, in order
	searchQuery url.Values // the last search request's parameters
	detailRefs  []string   // postings whose detail was requested
}

func (f *arbeitsagenturFake) GetJSONWithHeaders(_ context.Context, u string, headers map[string]string, v any) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.gotHeaders = headers
	if strings.Contains(u, arbeitsagenturDetailAPIURL) {
		enc := u[strings.LastIndex(u, "/")+1:]
		raw, err := base64.StdEncoding.DecodeString(enc)
		if err != nil {
			return err
		}
		ref := string(raw)
		f.detailRefs = append(f.detailRefs, ref)
		if f.detailErr[ref] {
			return errors.New("detail boom")
		}
		body := f.detailByRef[ref]
		if body == "" {
			body = `{}`
		}
		return json.Unmarshal([]byte(body), v)
	}
	pu, err := url.Parse(u)
	if err != nil {
		return err
	}
	f.searchQuery = pu.Query()
	page, err := strconv.Atoi(f.searchQuery.Get("page"))
	if err != nil {
		return err
	}
	f.searchPages = append(f.searchPages, page)
	if f.searchErr[page] {
		return errors.New("search boom")
	}
	body := f.searchByPage[page]
	if body == "" {
		body = `{"ergebnisliste":[],"maxErgebnisse":0}`
	}
	return json.Unmarshal([]byte(body), v)
}

// arbeitsagenturDetailJSON builds a jobdetails response carrying only the description this adapter reads.
func arbeitsagenturDetailJSON(desc string) string {
	b, _ := json.Marshal(map[string]string{"stellenangebotsBeschreibung": desc})
	return string(b)
}

func TestArbeitsagenturFetchMapsFirstPartyAndDropsExterne(t *testing.T) {
	const page1 = `{"maxErgebnisse":2,"ergebnisliste":[
	  {"referenznummer":"20177-44320844-717-S","stellenangebotsTitel":"Fachinformatiker*in","firma":"Boehringer Ingelheim Pharma GmbH & Co. KG","stellenlokationen":[{"adresse":{"ort":"Biberach an der Riß","region":"Baden-Württemberg","land":"Deutschland"}}],"datumErsteVeroeffentlichung":"2026-07-18","homeofficemoeglich":true},
	  {"referenznummer":"EXT-1","stellenangebotsTitel":"Re-listed","firma":"Other","stellenlokationen":[{"adresse":{"ort":"Berlin"}}],"datumErsteVeroeffentlichung":"2026-07-10","externeURL":"https://aubi-plus.de/x"},
	  {"referenznummer":"AC-2","stellenangebotsTitel":"DevOps Engineer","firma":"Acme GmbH","stellenlokationen":[{"adresse":{"ort":"München","region":"Bayern","land":"Deutschland"}}],"datumErsteVeroeffentlichung":"2026-07-15","homeofficemoeglich":false}
	]}`
	fake := &arbeitsagenturFake{
		searchByPage: map[int]string{1: page1},
		detailByRef: map[string]string{
			"20177-44320844-717-S": arbeitsagenturDetailJSON("Bei Boehringer Ingelheim entwickeln wir bahnbrechende Therapien."),
			"AC-2":                 arbeitsagenturDetailJSON("Wir suchen einen DevOps Engineer."),
		},
	}
	jobs, err := NewArbeitsagentur(fake).Fetch(context.Background(), CompanyEntry{
		Provider: "arbeitsagentur", Board: "Softwareentwicklung und Programmierung",
	})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	// The externeURL re-list is dropped; two first-party postings map.
	if len(jobs) != 2 {
		t.Fatalf("len(jobs) = %d, want 2 (externeURL dropped)", len(jobs))
	}
	// Header carried the static public key.
	if fake.gotHeaders["X-API-Key"] != arbeitsagenturAPIKey {
		t.Errorf("X-API-Key header = %q", fake.gotHeaders["X-API-Key"])
	}
	byID := map[string]Job{}
	for _, j := range jobs {
		byID[j.ExternalID] = j
	}
	j, ok := byID["20177-44320844-717-S"]
	if !ok {
		t.Fatalf("first-party posting not mapped; got %d jobs", len(jobs))
	}
	if j.URL != "https://www.arbeitsagentur.de/jobsuche/jobdetail/20177-44320844-717-S" {
		t.Errorf("URL = %q", j.URL)
	}
	if j.Title != "Fachinformatiker*in" || j.Company != "Boehringer Ingelheim Pharma GmbH & Co. KG" {
		t.Errorf("title/company wrong: %q / %q", j.Title, j.Company)
	}
	if j.Location != "Biberach an der Riß, Baden-Württemberg, Deutschland" {
		t.Errorf("Location = %q", j.Location)
	}
	if j.PostedAt == nil || j.PostedAt.Format("2006-01-02") != "2026-07-18" {
		t.Errorf("PostedAt = %v, want 2026-07-18", j.PostedAt)
	}
	// homeofficemoeglich:true alone says home office is POSSIBLE, not that the role is remote.
	if j.Remote || j.WorkMode != "hybrid" {
		t.Errorf("home-office job: Remote=%v WorkMode=%q, want false/hybrid", j.Remote, j.WorkMode)
	}
	if ac := byID["AC-2"]; ac.Remote || ac.WorkMode != "" {
		t.Errorf("non-home-office job AC-2: Remote=%v WorkMode=%q, want false/empty", ac.Remote, ac.WorkMode)
	}
}

// TestArbeitsagenturWorkModeFromHomeOffice pins the home-office mapping against postings
// captured live on 2026-10-29: the search result's homeofficemoeglich/homeofficetyp and the
// detail's homeofficeprozent. Only a stated 100% is remote; any other home-office posting
// sits at an on-site location and is hybrid; no home office states nothing.
func TestArbeitsagenturWorkModeFromHomeOffice(t *testing.T) {
	const page1 = `{"maxErgebnisse":4,"ergebnisliste":[
	  {"referenznummer":"17751-44537925-1028-S","stellenangebotsTitel":"Datenschutzkoordinator (w/m/d)","firma":"Die Autobahn GmbH des Bundes Niederlassung Nordost Stolpe","stellenlokationen":[{"adresse":{"plz":"16540","ort":"Hohen Neuendorf","region":"BRANDENBURG","land":"DEUTSCHLAND"}}],"datumErsteVeroeffentlichung":"2026-10-29","homeofficemoeglich":true,"homeofficetyp":"NACH_VEREINBARUNG"},
	  {"referenznummer":"10001-1003925365-S","stellenangebotsTitel":"2nd Level Support","firma":"Westhouse Professionals GmbH","stellenlokationen":[{"adresse":{"plz":"40764","ort":"Langenfeld (Rheinland)","region":"NORDRHEIN_WESTFALEN","land":"DEUTSCHLAND"}}],"datumErsteVeroeffentlichung":"2026-10-28","homeofficemoeglich":true,"homeofficetyp":"ANGABE_IN_PROZENT"},
	  {"referenznummer":"19913-3085121793142000-S","stellenangebotsTitel":"NTT DATA Deutschland SE: Lead Forward Deployment Engineer (w/m/x) - AI & Enterprise Solutions","firma":"NTT DATA Deutschland SE","stellenlokationen":[{"adresse":{"plz":"20457","ort":"Hamburg","region":"HAMBURG","land":"DEUTSCHLAND"}}],"datumErsteVeroeffentlichung":"2026-10-28","homeofficemoeglich":true,"homeofficetyp":"ANGABE_IN_PROZENT"},
	  {"referenznummer":"15861-44538481-1028-S","stellenangebotsTitel":"Abteilungsleitung Physical AI (m/w/d)","firma":"Fraunhofer-Gesellschaft e.V. Zentrale München","stellenlokationen":[{"adresse":{"plz":"53757","ort":"Sankt Augustin","region":"NORDRHEIN_WESTFALEN","land":"DEUTSCHLAND"}}],"datumErsteVeroeffentlichung":"2026-10-29","homeofficemoeglich":false}
	]}`
	fake := &arbeitsagenturFake{
		searchByPage: map[int]string{1: page1},
		detailByRef: map[string]string{
			"17751-44537925-1028-S":    `{"homeofficemoeglich":true,"homeofficetyp":"NACH_VEREINBARUNG"}`,
			"10001-1003925365-S":       `{"homeofficemoeglich":true,"homeofficetyp":"ANGABE_IN_PROZENT","homeofficeprozent":70}`,
			"19913-3085121793142000-S": `{"homeofficemoeglich":true,"homeofficetyp":"ANGABE_IN_PROZENT","homeofficeprozent":100}`,
			"15861-44538481-1028-S":    `{"homeofficemoeglich":false}`,
		},
	}
	jobs, err := NewArbeitsagentur(fake).Fetch(context.Background(), CompanyEntry{Board: "Informatik"})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	want := map[string]string{
		"17751-44537925-1028-S":    "hybrid", // home office "by arrangement"
		"10001-1003925365-S":       "hybrid", // 70% home office
		"19913-3085121793142000-S": "remote", // 100% home office
		"15861-44538481-1028-S":    "",       // no home office: silence, not on-site
	}
	if len(jobs) != len(want) {
		t.Fatalf("len(jobs) = %d, want %d", len(jobs), len(want))
	}
	for _, j := range jobs {
		if j.WorkMode != want[j.ExternalID] || j.Remote != (want[j.ExternalID] == "remote") {
			t.Errorf("%s: WorkMode=%q Remote=%v, want %q", j.ExternalID, j.WorkMode, j.Remote, want[j.ExternalID])
		}
	}
}

func TestArbeitsagenturScrapesDescription(t *testing.T) {
	const page1 = `{"maxErgebnisse":3,"ergebnisliste":[
	  {"referenznummer":"OK-1","stellenangebotsTitel":"A","firma":"Co","stellenlokationen":[{"adresse":{"ort":"Berlin"}}],"datumErsteVeroeffentlichung":"2026-07-18"},
	  {"referenznummer":"NODESC-2","stellenangebotsTitel":"B","firma":"Co","stellenlokationen":[{"adresse":{"ort":"Berlin"}}],"datumErsteVeroeffentlichung":"2026-07-18"},
	  {"referenznummer":"ERR-3","stellenangebotsTitel":"C","firma":"Co","stellenlokationen":[{"adresse":{"ort":"Berlin"}}],"datumErsteVeroeffentlichung":"2026-07-18"}
	]}`
	fake := &arbeitsagenturFake{
		searchByPage: map[int]string{1: page1},
		detailByRef: map[string]string{
			// The real Stellenbeschreibung is plain text with newline paragraphs, no markup.
			"OK-1": arbeitsagenturDetailJSON("Bei uns arbeitest du remote.\n\nZweiter Absatz mit Details."),
			// NODESC-2 has no entry, so the fake serves "{}" — an empty description.
		},
		detailErr: map[string]bool{"ERR-3": true},
	}
	jobs, err := NewArbeitsagentur(fake).Fetch(context.Background(), CompanyEntry{Board: "Informatik"})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if len(jobs) != 3 {
		t.Fatalf("len(jobs) = %d, want 3", len(jobs))
	}
	byID := map[string]Job{}
	for _, j := range jobs {
		byID[j.ExternalID] = j
	}
	// Plain-text newlines must be rebuilt into paragraph structure, not collapsed into one block.
	if d := byID["OK-1"].Description; !strings.Contains(d, "remote") || !strings.Contains(d, "Zweiter Absatz") || !strings.Contains(d, "<p>") {
		t.Errorf("OK-1 description = %q, want both paragraphs with rebuilt <p> structure", d)
	}
	// An empty description must not drop the posting; an unread detail leaves it to a later run.
	if j := byID["NODESC-2"]; j.Title != "B" || j.Description != "" || j.Deferred {
		t.Errorf("NODESC-2 = %+v, want the posting with an empty description", j)
	}
	if j := byID["ERR-3"]; !j.Deferred || j.Title != "" {
		t.Errorf("ERR-3 = %+v, want a deferred marker (detail fetch failed)", j)
	}
}

func TestArbeitsagenturWalksTheWholeField(t *testing.T) {
	fake := &arbeitsagenturFake{searchByPage: map[int]string{
		1: arbeitsagenturPage(arbeitsagenturPageSize, 1, 304),
		2: arbeitsagenturPage(arbeitsagenturPageSize, 101, 303),
		3: arbeitsagenturPage(arbeitsagenturPageSize, 201, 304),
		// Another index copy answers: it holds one posting less, and a row of page 3 comes again.
		4: arbeitsagenturPage(3, 300, 303),
	}}
	jobs, err := NewArbeitsagentur(fake).Fetch(context.Background(), CompanyEntry{Board: "Informatik"})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if !slices.Equal(fake.searchPages, []int{1, 2, 3, 4}) {
		t.Errorf("requested pages = %v, want [1 2 3 4]", fake.searchPages)
	}
	if want := 302; len(jobs) != want || len(fake.detailRefs) != want {
		t.Errorf("%d jobs from %d details, want %d of each", len(jobs), len(fake.detailRefs), want)
	}
	want := url.Values{"berufsfeld": {"Informatik"}, "externestellenboersen": {"false"}, "size": {"100"}, "page": {"4"}}
	if fake.searchQuery.Encode() != want.Encode() {
		t.Errorf("search query = %s, want %s: any other filter hides open postings and closes them", fake.searchQuery.Encode(), want.Encode())
	}
}

// The board-scoped sweep closes what a finished walk did not name, so an incomplete one must fail.
func TestArbeitsagenturFailsAnIncompleteWalk(t *testing.T) {
	full := func(page, total int) string {
		return arbeitsagenturPage(arbeitsagenturPageSize, (page-1)*arbeitsagenturPageSize+1, total)
	}
	pastTheCap, lostLastPage := map[int]string{100: arbeitsagenturPage(99, 9901, 9999)}, map[int]string{}
	for page := 1; page <= 99; page++ {
		pastTheCap[page], lostLastPage[page] = full(page, 10001), full(page, 10000)
	}
	for name, tc := range map[string]struct {
		fake *arbeitsagenturFake
		want string
	}{
		"a later page fails":               {&arbeitsagenturFake{searchByPage: map[int]string{1: full(1, 150)}, searchErr: map[int]bool{2: true}}, "page 2: search boom"},
		"a page is short":                  {&arbeitsagenturFake{searchByPage: map[int]string{1: full(1, 300), 2: arbeitsagenturPage(40, 101, 300)}}, "named 140 postings of the stated 300"},
		"a later page is empty":            {&arbeitsagenturFake{searchByPage: map[int]string{1: full(1, 300)}}, "named 100 postings of the stated 300"},
		"the last page of 100 is empty":    {&arbeitsagenturFake{searchByPage: lostLastPage}, "named 9900 postings of the stated 10000"},
		"a later page states far less":     {&arbeitsagenturFake{searchByPage: map[int]string{1: full(1, 150), 2: arbeitsagenturPage(20, 101, 120)}}, "named 120 postings of the stated 150"},
		"a page comes twice":               {&arbeitsagenturFake{searchByPage: map[int]string{1: full(1, 200), 2: full(1, 200)}}, "named 100 postings of the stated 200"},
		"no total is stated":               {&arbeitsagenturFake{searchByPage: map[int]string{1: full(1, 0)}}, "named 100 postings of the stated 0"},
		"a total is past the API's 10,000": {&arbeitsagenturFake{searchByPage: pastTheCap}, "holds 10001 postings"},
	} {
		jobs, err := NewArbeitsagentur(tc.fake).Fetch(context.Background(), CompanyEntry{Board: "Informatik"})
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %d jobs, error %v, want the board to fail with %q", name, len(jobs), err, tc.want)
		}
	}
}

// A stored posting is refreshed from the listing alone; details are read for new ones, up to the
// run's bound, and repeated runs reach the ones left over.
func TestArbeitsagenturReadsDetailsOfNewPostingsOnly(t *testing.T) {
	fake := &arbeitsagenturFake{searchByPage: map[int]string{1: arbeitsagenturPage(5, 1, 5)}}
	src := arbeitsagentur{http: fake, maxNewPerRun: 2}
	read := map[string]bool{}
	for run := 0; run < 200 && len(read) < 4; run++ {
		fake.detailRefs = nil
		jobs, err := src.FetchNew(context.Background(), CompanyEntry{Board: "Informatik"}, func(id string) bool { return id == "R-1" })
		if err != nil {
			t.Fatalf("FetchNew: %v", err)
		}
		refreshed, deferred := 0, 0
		for _, j := range jobs {
			switch {
			case j.SeenRefresh:
				refreshed++
			case j.Deferred:
				deferred++
			}
		}
		if len(jobs) != 5 || refreshed != 1 || deferred != 2 || len(fake.detailRefs) != 2 {
			t.Fatalf("%d postings, %d refreshed, %d deferred, details of %v; want 5, 1, 2 and two details", len(jobs), refreshed, deferred, fake.detailRefs)
		}
		for _, ref := range fake.detailRefs {
			read[ref] = true
		}
	}
	if want := map[string]bool{"R-2": true, "R-3": true, "R-4": true, "R-5": true}; !maps.Equal(read, want) {
		t.Errorf("details read over repeated runs = %v, want %v", read, want)
	}
}

// arbeitsagenturPage builds a search body of n first-party postings with ids offset by base, in a
// field that states total of them.
func arbeitsagenturPage(n, base, total int) string {
	items := make([]string, n)
	for i := range items {
		items[i] = fmt.Sprintf(`{"referenznummer":"R-%d","stellenangebotsTitel":"T","firma":"Co","stellenlokationen":[{"adresse":{"ort":"Berlin"}}],"datumErsteVeroeffentlichung":"2026-07-18"}`, base+i)
	}
	return fmt.Sprintf(`{"maxErgebnisse":%d,"ergebnisliste":[%s]}`, total, strings.Join(items, ","))
}

func TestArbeitsagenturProviderRegistered(t *testing.T) {
	if got := NewArbeitsagentur(nil).Provider(); got != "arbeitsagentur" {
		t.Errorf("Provider() = %q, want arbeitsagentur", got)
	}
	if _, ok := All(nil)["arbeitsagentur"]; !ok {
		t.Error("All() should register provider arbeitsagentur")
	}
	if !slices.Contains(FilterableProviders(), "arbeitsagentur") {
		t.Error("FilterableProviders() should include arbeitsagentur")
	}
}
