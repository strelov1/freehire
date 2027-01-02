package certifications

import (
	"context"
	"errors"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"

	dictcert "github.com/strelov1/freehire/internal/dict/certification"
	"github.com/strelov1/freehire/internal/ingest/sources"
	"github.com/strelov1/freehire/internal/platform/json"
)

type fakeClient struct {
	catalog string
	pages   map[string]string
	// missing answers 404 for a page not listed, instead of failing to answer.
	missing bool
}

func (f fakeClient) GetJSON(_ context.Context, _ string, v any) error {
	body, err := os.ReadFile(f.catalog)
	if err != nil {
		return err
	}
	return json.Unmarshal(body, v)
}

func (f fakeClient) GetText(_ context.Context, url string) (string, error) {
	page, ok := f.pages[url]
	if !ok && f.missing {
		return "", &sources.StatusError{Code: http.StatusNotFound}
	}
	if !ok {
		return "", errors.New("unreachable")
	}
	return page, nil
}

const msPages = "https://learn.microsoft.com/en-us/credentials/certifications/"

func TestMicrosoftLearnKeepsOnlyProgrammesThatCanStillBeEarned(t *testing.T) {
	c := fakeClient{catalog: "testdata/mslearn.json", pages: map[string]string{
		msPages + "azure-administrator/": `<p>This certification will retire on June 30, 2030.</p>`,
		msPages + "azure-security-engineer/": `<p>This certification, related exam, and renewal ` +
			`assessments was retired on August 31, 2026.</p>`,
	}}
	got, err := NewMicrosoftLearn(c).Fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	// MCSA is a retired family, a beta is not a programme yet, and the security engineer
	// page says it was retired.
	if len(got) != 1 {
		t.Fatalf("got %d certifications: %+v", len(got), got)
	}
	cert := got[0]
	want := Certification{
		ExternalID: "certification.azure-administrator",
		Slug:       "azure-administrator",
		Name:       "Microsoft Certified: Azure Administrator Associate",
		Issuer:     "Microsoft",
		Category:   CategoryCloud,
		Level:      LevelAssociate,
		URL:        msPages + "azure-administrator/",
	}
	if cert.ExternalID != want.ExternalID || cert.Slug != want.Slug || cert.Name != want.Name ||
		cert.Issuer != want.Issuer || cert.Category != want.Category || cert.Level != want.Level || cert.URL != want.URL {
		t.Errorf("got %+v, want %+v", cert, want)
	}
	if cert.Summary == "" || strings.Contains(cert.Summary, "<") {
		t.Errorf("summary %q", cert.Summary)
	}
	if !slices.Contains(cert.Skills, "azure") {
		t.Errorf("skills %v", cert.Skills)
	}
}

func TestMicrosoftRetirementNotices(t *testing.T) {
	for text, retired := range map[string]bool{
		"This certification has been retired.":                                              true,
		"This certification and the renewal assessment are retired.":                        true,
		"This certification, and related exam, was retired on June 30, 2026.":               true,
		"This certification will be retired on June 30, 2030.":                              false,
		"This certification is current. An older exam was retired.":                         false,
		"MOS 2013 certifications were fully retired on June 30, 2024.":                      true,
		"This certification\nand the renewal assessment\nare retired.":                      true,
		`<p>This certification and the <a href="x">renewal assessment</a> are retired.</p>`: true,
	} {
		if got := retiredNotice(text); got != retired {
			t.Errorf("retiredNotice(%q) = %v", text, got)
		}
	}
}

// One page that cannot be read makes the fetch partial, so nothing is closed for it; a
// page that does not exist is an answer, and the programme is simply not listed.
func TestMicrosoftLearnReportsAPartialFetch(t *testing.T) {
	c := fakeClient{catalog: "testdata/mslearn.json", pages: map[string]string{
		msPages + "azure-administrator/": `<p>Current.</p>`,
	}}
	got, err := NewMicrosoftLearn(c).Fetch(context.Background())
	if !errors.Is(err, ErrPartial) || len(got) != 1 {
		t.Errorf("got %d certifications, err %v", len(got), err)
	}

	c.missing = true
	got, err = NewMicrosoftLearn(c).Fetch(context.Background())
	if err != nil || len(got) != 1 {
		t.Errorf("missing pages: got %d certifications, err %v", len(got), err)
	}
}

// A page that cannot be read says nothing about retirement, so the programme is left out of
// this run; if none can be read the source has failed.
func TestMicrosoftLearnFailsWhenNoPageCanBeRead(t *testing.T) {
	_, err := NewMicrosoftLearn(fakeClient{catalog: "testdata/mslearn.json"}).Fetch(context.Background())
	if err == nil {
		t.Fatal("want an error")
	}
}

// An Office exam is not a cloud certification because its title names Microsoft 365.
func TestMicrosoftOfficeSpecialistIsNotCloud(t *testing.T) {
	got := msCategory("Microsoft Office Specialist: Word Associate (Microsoft 365 Apps)")
	if got != CategoryOther {
		t.Errorf("category %q, want %q", got, CategoryOther)
	}
}

func TestCuratedListIsWellFormed(t *testing.T) {
	certs, err := Curated().Fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	slugs := map[string]bool{}
	for _, c := range certs {
		if slugs[c.Slug] {
			t.Errorf("%s: listed twice", c.Slug)
		}
		slugs[c.Slug] = true
		if c.Name == "" || c.Issuer == "" || c.Summary == "" || !strings.HasPrefix(c.URL, "https://") {
			t.Errorf("%s: incomplete entry %+v", c.Slug, c)
		}
		if strings.Contains(c.URL, "?") {
			t.Errorf("%s: a url carries no query, so no tracking or partner code", c.Slug)
		}
		if !slices.Contains(Categories, c.Category) {
			t.Errorf("%s: category %q", c.Slug, c.Category)
		}
		if c.Level != "" && !slices.Contains(Levels, c.Level) {
			t.Errorf("%s: level %q", c.Slug, c.Level)
		}
		if c.Issuer == "Microsoft" {
			t.Errorf("%s: Microsoft's programmes come from its catalog", c.Slug)
		}
	}
}

// The slug is the certification dictionary's canonical, so a certification a CV claims and
// its page are one key. The full name, with and without its acronym, resolves to it.
func TestCuratedSlugsAreDictionaryCanonicals(t *testing.T) {
	certs, err := Curated().Fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range certs {
		bare, _, _ := strings.Cut(c.Name, " (")
		if got := dictcert.CanonicalizeListed([]string{bare}); !slices.Equal(got, []string{c.Slug}) {
			t.Errorf("dictionary reads %q as %v, want %s", bare, got, c.Slug)
		}
	}
}

// A phrase in the curated map belongs to a programme on the curated list, so a renamed slug
// cannot silently lose its count.
func TestSearchPhrasesNameListedProgrammes(t *testing.T) {
	certs, err := Curated().Fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	known := map[string]bool{}
	for _, c := range certs {
		known[c.Slug] = true
	}
	for slug := range curatedPhrases {
		if !known[slug] {
			t.Errorf("phrase for unknown programme %q", slug)
		}
	}
}

// The summary is whole sentences from the opening paragraphs: no warning box, no list, no
// sentence that only introduces one.
func TestSummarizeKeepsWholeSentences(t *testing.T) {
	long := strings.Repeat("You run Azure well. ", 40)
	got := summarize(`<div class="WARNING"><p>Warning</p><p>This exam will retire. <a href="x">Learn more</a>.</p></div>` +
		"\n<p>As a candidate, you manage Azure.</p>\n<p>You should be familiar with:</p>\n<ul><li>Servers</li></ul>\n<p>After the list.</p>")
	if got != "As a candidate, you manage Azure. After the list." {
		t.Errorf("summary %q", got)
	}
	// Text after a list is kept, and an introducing sentence is dropped or, when it is all
	// there is, closed where the list began.
	got = summarize("<p>You design systems. You should know:</p>\n<ul><li>Servers</li></ul>\n<p>You also mentor.</p>")
	if got != "You design systems. You also mentor." {
		t.Errorf("summary %q", got)
	}
	got = summarize("<p>You have expertise in solutions that run on Azure, including:</p>\n<ul><li>Compute</li></ul>")
	if got != "You have expertise in solutions that run on Azure." {
		t.Errorf("summary %q", got)
	}
	got = summarize("<p>" + long + "</p>")
	if len(got) > maxSummary || !strings.HasSuffix(got, "well.") {
		t.Errorf("long summary %q", got)
	}
}

// A level is read from the title even when the product follows in brackets.
func TestMicrosoftLevelBeforeABracket(t *testing.T) {
	for title, want := range map[string]string{
		"Microsoft Office Specialist: Word Expert (Microsoft 365 Apps)":    LevelExpert,
		"Microsoft Office Specialist: Word Associate (Microsoft 365 Apps)": LevelAssociate,
		"Microsoft Certified: Azure Administrator Associate":               LevelAssociate,
	} {
		if got := msLevel(msCertification{Title: title}); got != want {
			t.Errorf("msLevel(%q) = %q, want %q", title, got, want)
		}
	}
}
