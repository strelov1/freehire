package main

import (
	"context"
	"encoding/xml"
	"errors"
	"strings"
	"testing"

	"github.com/strelov1/freehire/internal/platform/json"
	"golang.org/x/net/html"

	"github.com/strelov1/freehire/internal/ingest/sources"
)

// errMissing is the sentinel the fake getter returns for an unmapped URL. In production the
// real client returns its own transport error for a missing board, treated identically.
var errMissing = errors.New("harvest: not found")

// fakeGetter decodes a canned body per URL into v; an unmapped URL is an error, standing
// in for the real client's response to a missing/moved board. It serves JSON (the API
// probers), POST-JSON (Workday's CXS listing), XML (the iCIMS/Deel sitemap probers), and
// HTML (the Freshteam listing prober), so it satisfies the wider httpClient.
type fakeGetter map[string]string

func (f fakeGetter) GetJSON(_ context.Context, url string, v any) error {
	body, ok := f[url]
	if !ok {
		return errMissing
	}
	return json.Unmarshal([]byte(body), v)
}

// PostJSON ignores the request body and returns the canned response for url, standing in
// for Workday's POST-only CXS listing.
func (f fakeGetter) PostJSON(_ context.Context, url string, _ any, v any) error {
	body, ok := f[url]
	if !ok {
		return errMissing
	}
	return json.Unmarshal([]byte(body), v)
}

func (f fakeGetter) GetXML(_ context.Context, url string, v any) error {
	body, ok := f[url]
	if !ok {
		return errMissing
	}
	return xml.Unmarshal([]byte(body), v)
}

// GetHTML parses the canned body for url as an HTML document, standing in for the real
// client's response to the Freshteam listing prober.
func (f fakeGetter) GetHTML(_ context.Context, url string) (*html.Node, error) {
	body, ok := f[url]
	if !ok {
		return nil, errMissing
	}
	return html.Parse(strings.NewReader(body))
}

// GetText serves the canned body as raw text (the Paycom prober reads the session JWT out
// of the portal page).
func (f fakeGetter) GetText(_ context.Context, url string) (string, error) {
	body, ok := f[url]
	if !ok {
		return "", errMissing
	}
	return body, nil
}

func (f fakeGetter) GetJSONWithHeaders(_ context.Context, url string, _ map[string]string, v any) error {
	return f.GetJSON(context.Background(), url, v)
}

func (f fakeGetter) PostJSONWithHeaders(_ context.Context, url string, _ map[string]string, body, v any) error {
	return f.PostJSON(context.Background(), url, body, v)
}

func TestGreenhouseProbe(t *testing.T) {
	g := greenhouseProber{}
	getter := fakeGetter{
		"https://boards-api.greenhouse.io/v1/boards/acme/jobs":  `{"jobs":[{"id":1},{"id":2}]}`,
		"https://boards-api.greenhouse.io/v1/boards/acme":       `{"name":"Acme Inc"}`,
		"https://boards-api.greenhouse.io/v1/boards/empty/jobs": `{"jobs":[]}`,
		// A board whose jobs endpoint works but metadata states no name, or does not answer,
		// reports none.
		"https://boards-api.greenhouse.io/v1/boards/noname/jobs": `{"jobs":[{"id":7}]}`,
		"https://boards-api.greenhouse.io/v1/boards/noname":      `{}`,
		"https://boards-api.greenhouse.io/v1/boards/nometa/jobs": `{"jobs":[{"id":8}]}`,
	}

	cases := []struct {
		slug     string
		wantName string
		wantN    int
	}{
		{"acme", "Acme Inc", 2},
		{"empty", "", 0},
		{"noname", "", 1},
		{"nometa", "", 1},
		{"gone", "", 0}, // absent from greenhouse (getter error) => skip, not failure
	}
	for _, tc := range cases {
		name, n, err := g.probe(context.Background(), getter, tc.slug)
		if err != nil {
			t.Errorf("%s: unexpected error %v", tc.slug, err)
		}
		if name != tc.wantName || n != tc.wantN {
			t.Errorf("%s: got (%q,%d), want (%q,%d)", tc.slug, name, n, tc.wantName, tc.wantN)
		}
	}
}

// A live board whose employer name could not be read reports "", so the seed's company labels it
// and the corroboration gate does not test a board token the employer never chose.
func TestAnUnreadableNameLeavesTheSeedCompany(t *testing.T) {
	getter := fakeGetter{
		"https://boards-api.greenhouse.io/v1/boards/acmeinc/jobs": `{"jobs":[{"id":1}]}`,
		sources.GupyJobsURL + "?subdomain=acmeinc":                `{"data":[{"id":1}]}`,
		"https://acmeinc.pandape.infojobs.com.br/Vacancies":       `<html><head><title>Vagas</title></head><body><span id="subTotal">1</span></body></html>`,
	}
	want := expectation{company: "Acme Inc"}
	for provider, p := range map[string]prober{
		"greenhouse": greenhouseProber{},
		"gupy":       gupyProber{},
		"pandape":    pandapeBrazilProber,
	} {
		t.Run(provider, func(t *testing.T) {
			name, n, err := p.probe(context.Background(), getter, "acmeinc")
			if err != nil || n != 1 {
				t.Fatalf("probe = (%q, %d, %v), want a live board", name, n, err)
			}
			reason, err := mismatchReason(context.Background(), getter, p, "acmeinc", name, want)
			if reason != "" || err != nil {
				t.Errorf(`mismatchReason = (%q, %v), want ("", nil)`, reason, err)
			}
			if got := chooseCompany(name, want.company, "acmeinc"); got != "Acme Inc" {
				t.Errorf("chooseCompany = %q, want the seed's company", got)
			}
		})
	}
}

func TestWorkdayProbe(t *testing.T) {
	p := workdayProber{}
	getter := fakeGetter{
		"https://aig.wd1.myworkdayjobs.com/wday/cxs/aig/early_careers/jobs": `{"total":9,"jobPostings":[{"title":"x"}]}`,
		"https://acme.wd5.myworkdayjobs.com/wday/cxs/acme/empty/jobs":       `{"total":0,"jobPostings":[]}`,
		"https://acme.impl-wd5.myworkdayjobs.com/wday/cxs/acme/demo/jobs":   `{"total":4,"jobPostings":[{"title":"x"}]}`,
	}
	// live: the tenant is a token derived from the board id, not a name Workday published,
	// so the prober reports none; count = total
	if name, n, err := p.probe(context.Background(), getter, "aig.wd1.myworkdayjobs.com/early_careers"); err != nil || name != "" || n != 9 {
		t.Errorf("live: got (%q,%d,%v), want (\"\",9,nil)", name, n, err)
	}
	// empty board => skip
	if name, n, err := p.probe(context.Background(), getter, "acme.wd5.myworkdayjobs.com/empty"); err != nil || name != "" || n != 0 {
		t.Errorf("empty: got (%q,%d,%v), want (\"\",0,nil)", name, n, err)
	}
	// absent (getter error) => skip
	if name, n, err := p.probe(context.Background(), getter, "gone.wd1.myworkdayjobs.com/site"); err != nil || name != "" || n != 0 {
		t.Errorf("gone: got (%q,%d,%v), want (\"\",0,nil)", name, n, err)
	}
	// an implementation tenant, which the catalogue refuses => skip
	if _, n, err := p.probe(context.Background(), getter, "acme.impl-wd5.myworkdayjobs.com/demo"); err != nil || n != 0 {
		t.Errorf("implementation tenant: got (%d,%v), want (0,nil)", n, err)
	}
	// malformed board id => skip
	if _, n, err := p.probe(context.Background(), getter, "no-slash"); err != nil || n != 0 {
		t.Errorf("malformed: got (%d,%v), want (0,nil)", n, err)
	}
}

// icimsSitemap builds an iCIMS sitemap urlset from the given locs, for prober tests.
func icimsSitemap(locs ...string) string {
	s := `<?xml version="1.0" encoding="utf-8"?><urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">`
	for _, l := range locs {
		s += `<url><loc>` + l + `</loc></url>`
	}
	return s + `</urlset>`
}

// TestICIMSProbe: the iCIMS prober validates a slug by counting job postings in its
// sitemap. A sitemap with ≥1 /jobs/<id>/ loc is a live board (name falls back to slug);
// a sitemap with only the non-posting search/intro entries, or an absent sitemap (404),
// is a ("",0,nil) skip — covering both observed dead shapes (HTTP 404, and HTTP 200 with
// zero jobs).
func TestICIMSProbe(t *testing.T) {
	p := icimsProber{}
	getter := fakeGetter{
		"https://careers-acme.icims.com/sitemap.xml": icimsSitemap(
			"https://careers-acme.icims.com/jobs/search",
			"https://careers-acme.icims.com/jobs/intro",
			"https://careers-acme.icims.com/jobs/101/role-a/job",
			"https://careers-acme.icims.com/jobs/102/role-b/job",
		),
		// 200 but only non-posting entries => zero jobs => skip.
		"https://careers-empty.icims.com/sitemap.xml": icimsSitemap(
			"https://careers-empty.icims.com/jobs/search",
		),
	}

	// Live board: the sitemap carries no company name, so none is reported; jobs > 0.
	if name, n, err := p.probe(context.Background(), getter, "acme"); err != nil || name != "" || n != 2 {
		t.Errorf("acme: got (%q,%d,%v), want (\"\",2,nil)", name, n, err)
	}
	// 200-with-zero-jobs => skip.
	if name, n, err := p.probe(context.Background(), getter, "empty"); err != nil || name != "" || n != 0 {
		t.Errorf("empty: got (%q,%d,%v), want (\"\",0,nil)", name, n, err)
	}
	// Absent sitemap (404 / getter error) => skip.
	if name, n, err := p.probe(context.Background(), getter, "gone"); err != nil || name != "" || n != 0 {
		t.Errorf("gone: got (%q,%d,%v), want (\"\",0,nil)", name, n, err)
	}

	// A vanity board IS the host. Rebuilding it as careers-<host>.icims.com asks for a name that
	// resolves nowhere, so the board would be reported dead rather than probed.
	vanity := fakeGetter{
		"https://pppl-princeton.icims.com/sitemap.xml": icimsSitemap(
			"https://pppl-princeton.icims.com/jobs/303/role/job",
		),
	}
	if name, n, err := p.probe(context.Background(), vanity, "pppl-princeton.icims.com"); err != nil || name != "" || n != 1 {
		t.Errorf("vanity: got (%q,%d,%v), want (\"\",1,nil)", name, n, err)
	}

	// A careers-home board serves a sitemap index whose sub-sitemap lists /jobs/<id>?lang=… locs,
	// and the same loc form can sit in a flat urlset; the crawl reads both.
	careersHome := fakeGetter{
		"https://careers.example.com/sitemap.xml": `<?xml version="1.0" encoding="utf-8"?>` +
			`<sitemapindex xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">` +
			`<sitemap><loc>https://careers.example.com/sitemap1.xml</loc></sitemap></sitemapindex>`,
		"https://careers.example.com/sitemap1.xml": icimsSitemap(
			"https://careers.example.com/jobs/27897?lang=en-us",
			"https://careers.example.com/jobs/27898?lang=en-us",
			"https://careers.example.com/jobs/search",
		),
		"https://flat.example.com/sitemap.xml": icimsSitemap(
			"https://flat.example.com/jobs/501?lang=en-us",
		),
	}
	if name, n, err := p.probe(context.Background(), careersHome, "careers.example.com"); err != nil || name != "" || n != 2 {
		t.Errorf("sitemap index: got (%q,%d,%v), want (\"\",2,nil)", name, n, err)
	}
	if name, n, err := p.probe(context.Background(), careersHome, "flat.example.com"); err != nil || name != "" || n != 1 {
		t.Errorf("flat careers-home: got (%q,%d,%v), want (\"\",1,nil)", name, n, err)
	}
}

// TestICIMSDedupKey: the catalogue spells the same board both ways, so the two must share a
// dedup key — but only for the "careers-" form, which is the one the adapter rebuilds. A vanity
// host without that prefix names a DIFFERENT site than the same string used as a bare slug, and
// folding those together would suppress a real board as a duplicate.
func TestICIMSDedupKey(t *testing.T) {
	cases := map[string]string{
		"careers-vet.icims.com":    "vet",
		"CAREERS-VET.ICIMS.COM":    "vet",
		"vet":                      "vet",
		"pppl-princeton.icims.com": "pppl-princeton.icims.com",
		"pppl-princeton":           "pppl-princeton",
		"careers-.icims.com":       "careers-.icims.com",
		"careers.docusign.com":     "careers.docusign.com",
	}
	for in, want := range cases {
		if got := (icimsProber{}).dedupKey(in); got != want {
			t.Errorf("dedupKey(%q) = %q, want %q", in, got, want)
		}
	}
}

// These platforms publish no employer name in their payloads, so a live board reports "" as
// its name and takes its label from the seed; an empty or absent board is a ("",0,nil) skip.
// The empty name is the contract the corroboration gate relies on: a derived token here
// (a slug, a tenant, a host) would be indistinguishable from a name the platform published,
// and would gate the board against something the employer never chose.
func TestNamelessProbers(t *testing.T) {
	cases := []struct {
		name   string
		p      prober
		getter fakeGetter
		live   string // a slug that returns jobs
		empty  string // a slug that returns an empty board
	}{
		{
			name: "lever",
			p:    leverProber{},
			getter: fakeGetter{
				"https://api.lever.co/v0/postings/acme?mode=json":  `[{"id":"a"},{"id":"b"},{"id":"c"}]`,
				"https://api.lever.co/v0/postings/empty?mode=json": `[]`,
			},
			live: "acme", empty: "empty",
		},
		{
			name: "ashby",
			p:    ashbyProber{},
			getter: fakeGetter{
				"https://api.ashbyhq.com/posting-api/job-board/acme":  `{"jobs":[{"id":"a"},{"id":"b"}]}`,
				"https://api.ashbyhq.com/posting-api/job-board/empty": `{"jobs":[]}`,
			},
			live: "acme", empty: "empty",
		},
		{
			name: "bamboohr",
			p:    bamboohrProber{},
			getter: fakeGetter{
				"https://acme.bamboohr.com/careers/list":  `{"result":[{"id":"1"}]}`,
				"https://empty.bamboohr.com/careers/list": `{"result":[]}`,
			},
			live: "acme", empty: "empty",
		},
		{
			name: "pinpoint",
			p:    pinpointProber{},
			getter: fakeGetter{
				"https://acme.pinpointhq.com/postings.json":  `{"data":[{"id":"1"}]}`,
				"https://empty.pinpointhq.com/postings.json": `{"data":[]}`,
			},
			live: "acme", empty: "empty",
		},
		{
			name: "trakstar",
			p:    trakstarProber{},
			getter: fakeGetter{
				"https://acme.hire.trakstar.com/jobfeeds/acme":   `<rss><channel><item><title>Eng</title></item></channel></rss>`,
				"https://empty.hire.trakstar.com/jobfeeds/empty": `<rss><channel></channel></rss>`,
			},
			live: "acme", empty: "empty",
		},
		{
			name: "personio",
			p:    personioProber{},
			getter: fakeGetter{
				"https://acme.jobs.personio.com/xml":  `<workzag-jobs><position><id>1</id></position></workzag-jobs>`,
				"https://empty.jobs.personio.com/xml": `<workzag-jobs></workzag-jobs>`,
			},
			live: "acme", empty: "empty",
		},
		{
			name: "deel",
			p:    deelProber{},
			getter: fakeGetter{
				"https://jobs.deel.com/acme/sitemap.xml":  `<urlset><url><loc>https://jobs.deel.com/acme/job-details/1</loc></url></urlset>`,
				"https://jobs.deel.com/empty/sitemap.xml": `<urlset><url><loc>https://jobs.deel.com/empty</loc></url></urlset>`,
			},
			live: "acme", empty: "empty",
		},
		{
			name: "freshteam",
			p:    freshteamProber{},
			getter: fakeGetter{
				"https://acme.freshteam.com/jobs":  `<html><body><a href="/jobs/abcdefghijkl/engineer">Engineer</a></body></html>`,
				"https://empty.freshteam.com/jobs": `<html><body><a href="/jobs/search">Search</a></body></html>`,
			},
			live: "acme", empty: "empty",
		},
		{
			name: "jobvite",
			p:    jobviteProber{},
			getter: fakeGetter{
				// Live: a /<slug>/job/<code> permalink. Empty: only the /jobs and /jobAlerts
				// nav anchors, which the job pattern must not count.
				"https://jobs.jobvite.com/acme/jobs":  `<html><body><a href="/acme/job/ojJpAfwL">Engineer</a></body></html>`,
				"https://jobs.jobvite.com/empty/jobs": `<html><body><a href="/empty/jobs">All</a><a href="/empty/jobAlerts">Alerts</a></body></html>`,
			},
			live: "acme", empty: "empty",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Live board: no name reported, jobs > 0.
			name, n, err := tc.p.probe(context.Background(), tc.getter, tc.live)
			if err != nil || name != "" || n == 0 {
				t.Errorf("live: got (%q,%d,%v), want (\"\",>0,nil)", name, n, err)
			}
			// Empty board.
			if name, n, err := tc.p.probe(context.Background(), tc.getter, tc.empty); err != nil || name != "" || n != 0 {
				t.Errorf("empty: got (%q,%d,%v), want (\"\",0,nil)", name, n, err)
			}
			// Absent board (getter error) => skip.
			if name, n, err := tc.p.probe(context.Background(), tc.getter, "gone"); err != nil || name != "" || n != 0 {
				t.Errorf("gone: got (%q,%d,%v), want (\"\",0,nil)", name, n, err)
			}
		})
	}
}

// Gem posts every board to one GraphQL URL, so liveness turns on the response's jobPostings,
// not the URL. The two cases use distinct getters rather than distinct slugs.
func TestGemProbe(t *testing.T) {
	p := gemProber{}
	live := fakeGetter{"https://jobs.gem.com/api/public/graphql": `{"data":{"oatsExternalJobPostings":{"jobPostings":[{"extId":"x"},{"extId":"y"}]}}}`}
	// Gem publishes no employer name, so the prober reports none — the contract that lets
	// the corroboration gate tell "no name" from "a name that disagrees".
	if name, n, err := p.probe(context.Background(), live, "acme"); err != nil || name != "" || n != 2 {
		t.Errorf("live: got (%q,%d,%v), want (\"\",2,nil)", name, n, err)
	}
	empty := fakeGetter{"https://jobs.gem.com/api/public/graphql": `{"data":{"oatsExternalJobPostings":{"jobPostings":[]}}}`}
	if name, n, err := p.probe(context.Background(), empty, "acme"); err != nil || name != "" || n != 0 {
		t.Errorf("empty: got (%q,%d,%v), want (\"\",0,nil)", name, n, err)
	}
	// A board the API rejects (getter error) => skip, not failure.
	if name, n, err := p.probe(context.Background(), fakeGetter{}, "gone"); err != nil || name != "" || n != 0 {
		t.Errorf("gone: got (%q,%d,%v), want (\"\",0,nil)", name, n, err)
	}
}

// A name-derived seed carries a bare company name, but a Teamtailor board is a HOST. Probing
// the bare name asks for https://acme/jobs, which never resolves, and the prober reads that as
// "no board" — so a whole harvest found nothing and reported answered=0 (2026-10-23, 57k
// candidates). The vendor sub-domain is where a name-derived board lives; a token that already
// names a host (an employer's own careers domain) is left alone.
func TestTeamtailorBoardIDMapsABareNameToTheVendorHost(t *testing.T) {
	for token, want := range map[string]string{
		"acme":                "acme.teamtailor.com",
		"acme.teamtailor.com": "acme.teamtailor.com",
		"careers.acme.com":    "careers.acme.com",
	} {
		if got := (teamtailorProber{}).boardID(token); got != want {
			t.Errorf("boardID(%q) = %q, want %q", token, got, want)
		}
	}
}

// tibber.teamtailor.com answers with jobs.tibber.com's listing (a redirect the client follows).
// Keeping the vendor host would register the same board twice and store every posting twice, so
// a page whose og:url names another host is not a board at the probed host.
func TestTeamtailorProbeSkipsAHostThatServesAnotherHostsBoard(t *testing.T) {
	getter := fakeGetter{
		"https://tibber.teamtailor.com/jobs?page=1": `<html><head>` +
			`<meta property="og:url" content="https://jobs.tibber.com/jobs?page=1">` +
			`<meta property="og:site_name" content="Tibber"></head>` +
			`<body><a href="/jobs/1234-engineer">Engineer</a></body></html>`,
		"https://acme.teamtailor.com/jobs?page=1": `<html><head>` +
			`<meta property="og:url" content="https://acme.teamtailor.com/jobs?page=1">` +
			`<meta property="og:site_name" content="Acme"></head>` +
			`<body><a href="/jobs/1-engineer">Engineer</a></body></html>`,
	}
	if name, n, err := (teamtailorProber{}).probe(context.Background(), getter, "tibber.teamtailor.com"); err != nil || name != "" || n != 0 {
		t.Errorf("redirected host: got (%q,%d,%v), want (\"\",0,nil)", name, n, err)
	}
	if name, n, err := (teamtailorProber{}).probe(context.Background(), getter, "acme.teamtailor.com"); err != nil || name != "Acme" || n != 1 {
		t.Errorf("own host: got (%q,%d,%v), want (\"Acme\",1,nil)", name, n, err)
	}
}

// personioFeedOff answers every Personio XML feed with the 404 a tenant serves once it has
// switched the feed off, and everything else from the canned map.
type personioFeedOff struct{ fakeGetter }

func (personioFeedOff) GetXML(_ context.Context, url string, _ any) error {
	return &sources.StatusError{Method: "GET", Code: 404, URL: url}
}

// A tenant with its XML feed switched off still lists its jobs over search.json, which the
// adapter falls back to — so the prober must accept it on that evidence (measured
// 2026-10-25: 120 of 146 German tenants were reachable only this way).
func TestPersonioProberAcceptsABoardListedOnlyOverSearchJSON(t *testing.T) {
	g := personioFeedOff{fakeGetter{
		"https://acme.jobs.personio.com/search.json":  `[{"id":1,"name":"Engineer"},{"id":2,"name":"Designer"}]`,
		"https://empty.jobs.personio.com/search.json": `[]`,
	}}
	if _, n, _ := (personioProber{}).probe(context.Background(), g, "acme"); n != 2 {
		t.Errorf("acme: count = %d, want 2 from search.json", n)
	}
	if _, n, _ := (personioProber{}).probe(context.Background(), g, "empty"); n != 0 {
		t.Errorf("empty: count = %d, want 0", n)
	}
	if _, n, _ := (personioProber{}).probe(context.Background(), g, "gone"); n != 0 {
		t.Errorf("gone: count = %d, want 0 when neither listing answers", n)
	}
}
