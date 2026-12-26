package sources

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"golang.org/x/net/html"
)

// avatureFieldsHTML renders sidebar fields the way a JobDetail page does, from label/value pairs.
func avatureFieldsHTML(pairs ...string) string {
	var b strings.Builder
	for pair := range slices.Chunk(pairs, 2) {
		b.WriteString(`<div class="article__content__view__field"><div class="article__content__view__field__label">` + pair[0] +
			`</div><div class="article__content__view__field__value">` + pair[1] + `</div></div>`)
	}
	return b.String()
}

// avatureLDHTML renders the schema.org posting some tenants add, from the fields given.
func avatureLDHTML(fields string) string {
	return `<script type="application/ld+json">{"@context":"http://schema.org","@type":"JobPosting",` + fields + `}</script>`
}

func avatureTestPage(t *testing.T, page string) (*html.Node, avatureLD) {
	t.Helper()
	root := parseHTML(t, page)
	var ld avatureLD
	LDJobPosting(root, &ld)
	return root, ld
}

func TestAvatureLocation(t *testing.T) {
	const (
		salt     = `"jobLocation":{"@type":"Place","address":{"addressCountry":"United States"}}`
		rosewood = `"jobLocation":{"@type":"Place","address":{"addressLocality":"Guangzhou City","addressRegion":"Guangdong","addressCountry":"China"}}`
		taiwan   = `"jobLocation":{"@type":"Place","address":{"addressLocality":"Taiwan","addressRegion":"Taiwan","addressCountry":"Taiwan"}}`
		delta    = `"jobLocation":{"@type":"Place","address":{"addressLocality":"","addressRegion":null,"addressCountry":null}}`
		nva      = `<p><span data-map="item-title"><strong>City:</strong></span> <span data-map="item-value"> Wesley Chapel </span></p>
<p><span data-map="item-title"><strong>State:</strong></span> <span data-map="item-value"> Florida </span></p>`
	)
	const inline = `<div class="article__content__view__field"><div class="article__content__view__field__value"><strong>Locations</strong>: Austin, Texas&nbsp;</div></div>`
	cases := map[string]struct{ page, want string }{
		"inline value first":          {avatureFieldsHTML("City", "Orlando") + inline, "Austin, Texas"},
		"one field, label with colon": {avatureFieldsHTML("Location:", "London, United Kingdom"), "London, United Kingdom"},
		"parts joined smallest first": {avatureFieldsHTML("Country/Region", "United States", "State", "Kansas", "City", "Wichita"), "Wichita, Kansas, United States"},
		"Rosewood's parts":            {avatureFieldsHTML("Country/Region", "United Kingdom", "Province/City", "London"), "London, United Kingdom"},
		"a repeated part counts once": {avatureFieldsHTML("City", "Remote", "State", "Remote"), "Remote"},
		"one field wins over parts":   {avatureFieldsHTML("Country", "Portugal", "Location(s)", "Porto, Portugal"), "Porto, Portugal"},
		"spacing is collapsed":        {avatureFieldsHTML("Location", "Bogota,&nbsp; Colombia"), "Bogota, Colombia"},
		"a city wins over a street":   {avatureFieldsHTML("Location", "2533 N 75th Ave", "State", "Arizona", "City", "Phoenix") + avatureLDHTML(salt), "Phoenix, Arizona"},
		"a full address wins":         {avatureFieldsHTML("Province/City", "Guangzhou", "Location", "New World Guangzhou") + avatureLDHTML(rosewood), "Guangzhou City, Guangdong, China"},
		"a repeated address part":     {avatureLDHTML(taiwan), "Taiwan"},
		"an address of nothing":       {avatureFieldsHTML("Location", "Pune") + avatureLDHTML(delta), "Pune"},
		"a country, when it is all":   {avatureLDHTML(salt), "United States"},
		"NVA's marks":                 {nva, "Wesley Chapel, Florida"},
		"Pomerleau's list":            {avatureFieldsHTML("Job Location", "<ul><li><span>Dorval, QC</span></li><li><span>Montreal, QC</span></li></ul>"), "Dorval, QC; Montreal, QC"},
		"no place":                    {avatureFieldsHTML("Position number", "50575164"), ""},
	}
	for name, tc := range cases {
		if got := avatureLocation(avatureTestPage(t, tc.page)); got != tc.want {
			t.Errorf("%s: got %q, want %q", name, got, tc.want)
		}
	}
}

func TestAvatureStatedWorkMode(t *testing.T) {
	cases := map[string]struct{ page, want string }{
		"another tenant's label":             {avatureFieldsHTML("Workplace Type", "Hybrid"), "hybrid"},
		"an unrecognized value is passed by": {avatureFieldsHTML("Work Type", "Remote", "Work Model", "Flexible"), "remote"},
		"a work type that is no mode":        {avatureFieldsHTML("Work Type", "Full time"), ""},
		"eligibility is not a mode":          {avatureFieldsHTML("Remote Eligible", "No"), ""},
	}
	for name, tc := range cases {
		if got := avatureStatedWorkMode(parseHTML(t, tc.page)); got != tc.want {
			t.Errorf("%s: got %q, want %q", name, got, tc.want)
		}
	}
}

func TestAvaturePostedAt(t *testing.T) {
	cases := map[string]struct{ page, want string }{
		"day, month name, year":     {avatureFieldsHTML("Date Published", "10-Nov-2026"), "2026-11-10"},
		"written out":               {avatureFieldsHTML("Posted Date", "Tuesday, December 1, 2026"), "2026-12-01"},
		"numeric, day past 12":      {avatureFieldsHTML("POSTING DATE", "11/24/2026"), "2026-11-24"},
		"numeric with dashes":       {avatureFieldsHTML("Date Posted", "11-24-2026"), "2026-11-24"},
		"numeric, day first":        {avatureFieldsHTML("Date Posted", "24/11/2026"), "2026-11-24"},
		"numeric, ambiguous":        {avatureFieldsHTML("Date Posted", "11/10/2026"), ""},
		"in the future":             {avatureFieldsHTML("Date", "12/31/2099"), ""},
		"not a date":                {avatureFieldsHTML("Date", "Open until filled"), ""},
		"Platinion's marks":         {`<p class="fieldSetLabel"> Posted </p><div class="fieldSetValue"> 25-Jun-2026 </div>`, "2026-06-25"},
		"ambiguous, stated in data": {avatureFieldsHTML("Date Published", "12-08-2026") + avatureLDHTML(`"datePosted":"2026-12-08"`), "2026-12-08"},
		"a time in the data":        {avatureLDHTML(`"datePosted":"2026-11-24T08:00:00Z"`), "2026-11-24"},
		"the page's own date first": {avatureFieldsHTML("Date Posted", "10-Jun-2026") + avatureLDHTML(`"datePosted":"2026-04-09"`), "2026-06-10"},
	}
	for name, tc := range cases {
		got := ""
		if posted := avaturePostedAt(avatureTestPage(t, tc.page)); posted != nil {
			got = posted.Format("2006-01-02")
		}
		if got != tc.want {
			t.Errorf("%s: got %q, want %q", name, got, tc.want)
		}
	}
}

// Eight tenants' pages hold none of the field blocks. They were read as pages without an ad.
func TestAvatureDetailReadsPagesWithoutFieldBlocks(t *testing.T) {
	const loc = "https://careers.nva.com/careers/JobDetail/Veterinary-Receptionist/36464"
	const title = `<meta property="og:title" content="R&amp;amp;D Nurse">`
	const sections = `<h3>Summary</h3><div itemprop="description"><p>Greets clients.</p></div><h3>Requirements</h3><div itemprop="description"><ul><li>A licence</li></ul></div>`
	cases := map[string]struct {
		page  string
		found bool
		err   error
		want  []string
	}{
		"marked sections (NVA)":   {title + sections, true, nil, []string{"Greets clients.", "A licence"}},
		"schema.org (Metro Bank)": {avatureLDHTML(`"title":"R&amp;D Nurse","description":"&lt;p&gt;Greets clients.&lt;/p&gt;&lt;ul&gt;&lt;li&gt;A licence&lt;/li&gt;&lt;/ul&gt;"`), true, nil, []string{"<p>Greets clients.</p>", "<li>A licence</li>"}},
		"empty marked sections":   {avatureLDHTML(`"title":"R&amp;D Nurse","description":"&lt;p&gt;Greets clients.&lt;/p&gt;"`) + `<div itemprop="description"> <br></div><div itemprop="description"><script>track()</script></div>`, true, nil, []string{"<p>Greets clients.</p>"}},
		"marked noindex (Epic)":   {`<meta name="robots" content="noindex">` + title + sections, false, nil, nil},
		"a challenge page":        {`<meta name="robots" content="noindex, nofollow"><p>Checking your browser.</p>`, false, errAvatureHusk, nil},
	}
	for name, tc := range cases {
		fake := (&routedHTTP{}).route("/JobDetail/", tc.page)
		job, found, err := avature{http: fake}.detail(context.Background(), CompanyEntry{Company: "NVA"}, avaturePosting{sitemapLoc: sitemapLoc{Loc: loc}})
		if !errors.Is(err, tc.err) || found != tc.found {
			t.Errorf("%s: found = %v, err = %v, want %v, %v", name, found, err, tc.found, tc.err)
			continue
		}
		if found && job.Title != "R&D Nurse" {
			t.Errorf("%s: title = %q, want it without HTML codes", name, job.Title)
		}
		for _, want := range tc.want {
			if !strings.Contains(job.Description, want) {
				t.Errorf("%s: description = %q, want %q in it", name, job.Description, want)
			}
		}
	}
}

// The places a posting's page does not state among its facts: the search page's, then the page title's.
func TestAvatureTakesThePlaceFromTheSearchPageOrTheTitle(t *testing.T) {
	const page = `<meta property="og:title" content="Nurse"><div class="article__content__view__field"><div class="article__content__view__field__value"><p>Care for patients.</p></div></div>`
	link := func(posting string) string { return `<a href="` + avatureKochPortal + posting + `">Nurse</a>` }
	const listed = `<span class="list-item-location"> Los Angeles,  CA, USA </span>`
	fake := avatureKoch().
		route("/careers/SearchJobs", `<article>`+link("JobDetail/Nurse/1")+listed+`</article><article>`+link("JobDetail/Nurse/2")+listed+
			`</article><article>`+link("JobDetail/Nurse/3")+`</article><article>`+link("JobDetail/Nurse/4")+`</article><article>`+link("JobDetail/Nurse/5")+`</article>`).
		route("/JobDetail/Nurse/1", page).
		route("/JobDetail/Nurse/2", page+avatureFieldsHTML("Location", "Santa Monica")).
		route("/JobDetail/Nurse/3", `<title>Nurse - Birmingham, AL, United States - 3 - Optavise</title>`+page).
		route("/JobDetail/Nurse/4", `<title>Nurse -  - 4 - UCLA Health</title>`+page).
		route("/JobDetail/Nurse/5", `<title>Night  Nurse - Boston - 5 - Optavise</title>`+strings.Replace(page, "Nurse", "Night  Nurse", 1))
	jobs, err := NewAvature(fake).Fetch(context.Background(), CompanyEntry{Board: "koch.avature.net"})
	if err != nil || len(jobs) != 5 {
		t.Fatalf("Fetch: %d jobs, %v", len(jobs), err)
	}
	want := map[string]string{"1": "Los Angeles, CA, USA", "2": "Santa Monica", "3": "Birmingham, AL, United States", "4": "", "5": "Boston"}
	for _, job := range jobs {
		if job.Location != want[job.ExternalID] {
			t.Errorf("posting %s: location = %q, want %q", job.ExternalID, job.Location, want[job.ExternalID])
		}
	}
}

// EA renders a posting's further locations as a list, which was read as body text.
func TestAvatureDescriptionLeavesOutTheLocationsDataSet(t *testing.T) {
	page := `<div class="article__content__view__field"><div class="article__content__view__field__value"><strong>Locations</strong>: Vancouver, Canada&nbsp;
<ul class="MultipleDataSetFields"><li class="MultipleDataSetField"><span>Location:</span> <span>Orlando</span></li></ul></div></div>
<div class="article__content__view__field"><div class="article__content__view__field__value"><p>Run the food program.</p></div></div>`
	root, ld := avatureTestPage(t, page)
	if got := avatureDescription(root); strings.Contains(got, "Orlando") || !strings.Contains(got, "food program") {
		t.Errorf("description = %q, want the body without the places", got)
	}
	if got := avatureLocation(root, ld); got != "Vancouver, Canada" {
		t.Errorf("location = %q, want the primary one", got)
	}
}

// Synopsys, Justice and others put the ad itself under a sidebar label. Only the unlabeled fields
// were read, so what was stored of such a posting was its closing legal notice.
func TestAvatureDescriptionKeepsLabeledProse(t *testing.T) {
	page := avatureFieldsHTML(
		"Job Description &amp; Requirements", "<p>Design the verification flow.</p>",
		"Overview of the job", strings.Repeat("Support prisoners through their sentence.<br>", 10),
		"Hire Type", "Employee",
		"Address", "1 Main Street<br>Austin") +
		`<div class="article__content__view__field"><div class="article__content__view__field__value"><p>Equal opportunity employer.</p></div></div>`
	got := sanitizeHTML(avatureDescription(parseHTML(t, page)))

	at := -1
	for _, want := range []string{"<h3>Job Description &amp; Requirements</h3>", "verification flow", "<h3>Overview of the job</h3>", "Support prisoners", "Equal opportunity"} {
		i := strings.Index(got, want)
		if i <= at {
			t.Fatalf("%q is missing or out of page order in %q", want, got)
		}
		at = i
	}
	for _, fact := range []string{"Employee", "Main Street"} {
		if strings.Contains(got, fact) {
			t.Errorf("a sidebar fact %q was read as body text: %q", fact, got)
		}
	}
}
