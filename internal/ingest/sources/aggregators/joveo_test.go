package aggregators

import (
	"github.com/strelov1/freehire/internal/dict/vocab"
	"github.com/strelov1/freehire/internal/ingest/sources/kit"

	"context"
	"encoding/xml"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
)

// joveoHTTP serves one XML body (or an error) and records the URL asked for.
type joveoHTTP struct {
	body   string
	err    error
	gotURL string
}

func (f *joveoHTTP) GetXML(_ context.Context, u string, v any) error {
	f.gotURL = u
	if f.err != nil {
		return f.err
	}
	return xml.Unmarshal([]byte(f.body), v)
}

func (f *joveoHTTP) GetXMLResolved(ctx context.Context, u string, v any) (string, error) {
	return u, f.GetXML(ctx, u, v)
}

const joveoTestFeedURL = "https://joveo-test.s3-accelerate.amazonaws.com/feed.xml"

func joveoFixture(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile("testdata/joveo_feed.xml")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestJoveoCollapsesCityCopiesIntoOnePosting(t *testing.T) {
	h := &joveoHTTP{body: joveoFixture(t)}
	jobs, err := NewJoveo(h).Fetch(context.Background(), kit.CompanyEntry{Board: joveoTestFeedURL})
	if err != nil {
		t.Fatal(err)
	}
	if h.gotURL != joveoTestFeedURL {
		t.Errorf("fetched %q, want the board URL", h.gotURL)
	}
	// The fixture holds three city copies of one posting and one other posting.
	if len(jobs) != 2 {
		t.Fatalf("got %d jobs, want 2: %+v", len(jobs), jobs)
	}
	var fa kit.Job
	for _, j := range jobs {
		if j.Title == "Finance & Accounting Specialist (QuickBooks)" {
			fa = j
		}
	}
	// The copy with the smallest reference number (the bare one, no -expVer suffix) is kept, and
	// its tracking URL passes through untouched.
	wantURL := "https://tracking.example.com/v2/job?jx=test001&jz=campaign1"
	if fa.URL != wantURL {
		t.Errorf("URL = %q, want %q", fa.URL, wantURL)
	}
	if fa.Company != "Example Co" || fa.Location != joveoLocation || !fa.Remote || fa.WorkMode != "remote" {
		t.Errorf("unexpected posting fields: %+v", fa)
	}
	if fa.EmploymentType != "freelance" {
		t.Errorf("EmploymentType = %q, want freelance", fa.EmploymentType)
	}
	if !slices.Contains(vocab.EmploymentTypeValues, fa.EmploymentType) {
		t.Errorf("EmploymentType %q is not in vocab.EmploymentTypeValues", fa.EmploymentType)
	}
	if fa.PostedAt == nil || fa.PostedAt.Format("2006-01-02") != "2026-12-03" {
		t.Errorf("PostedAt = %v, want 2026-12-03", fa.PostedAt)
	}
	if !strings.Contains(fa.Description, "short test description") {
		t.Errorf("Description = %q", fa.Description)
	}
}

func TestJoveoIDIsStableWhenTheFeedReshufflesItsCopies(t *testing.T) {
	feed := joveoFixture(t)
	first, err := NewJoveo(&joveoHTTP{body: feed}).Fetch(context.Background(), kit.CompanyEntry{Board: joveoTestFeedURL})
	if err != nil {
		t.Fatal(err)
	}
	// Drop the city copies: only the bare reference of each posting is left.
	var kept []string
	for _, block := range strings.SplitAfter(feed, "</job>") {
		if strings.Contains(block, "-expVer-1") {
			continue
		}
		kept = append(kept, block)
	}
	second, err := NewJoveo(&joveoHTTP{body: strings.Join(kept, "")}).Fetch(context.Background(), kit.CompanyEntry{Board: joveoTestFeedURL})
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]string{}
	for _, j := range first {
		ids[j.Title] = j.ExternalID
	}
	for _, j := range second {
		if ids[j.Title] != j.ExternalID {
			t.Errorf("%q: id %q became %q", j.Title, ids[j.Title], j.ExternalID)
		}
	}
}

func TestJoveoFailsRatherThanReturnAnEmptyCatalogue(t *testing.T) {
	for name, h := range map[string]*joveoHTTP{
		"transport error": {err: errors.New("unexpected status 503")},
		"empty feed":      {body: "<source><publisher>x</publisher></source>"},
		"no usable rows":  {body: "<source><job><title>T</title><referencenumber>r1</referencenumber></job></source>"},
	} {
		if _, err := NewJoveo(h).Fetch(context.Background(), kit.CompanyEntry{Board: joveoTestFeedURL}); err == nil {
			t.Errorf("%s: want an error, got none", name)
		}
	}
}

func TestJoveoRejectsANonHTTPSBoard(t *testing.T) {
	src := NewJoveo(&joveoHTTP{}).(joveo)
	for _, board := range []string{"", "workada", "http://example.com/feed.xml", "file:///etc/passwd"} {
		if src.ValidateBoard(board) == nil {
			t.Errorf("ValidateBoard(%q) = nil, want an error", board)
		}
	}
	if err := src.ValidateBoard(joveoTestFeedURL); err != nil {
		t.Errorf("ValidateBoard(feed URL) = %v", err)
	}
}

func TestJoveoFallsBackToTheFeedCategoryOnlyForAnUnplacedTitle(t *testing.T) {
	for _, c := range []struct{ title, feedCategory, want string }{
		// The title dictionary places it: the pipeline decides, the adapter stays silent.
		{"Graphic Designer (Remote)", "Design & Graphics", ""},
		// The title says nothing the dictionary knows: the feed's category fills it.
		{"Document Specialist (Remote)", "3D & CAD", "creative"},
		{"HubSpot Consultant", "CRM & Sales", "sales"},
		// An unknown feed value leaves it to the pipeline.
		{"Document Specialist (Remote)", "Something New", ""},
	} {
		got := joveoJob{Title: c.title, Category: c.feedCategory}.category()
		if got != c.want {
			t.Errorf("category(%q, %q) = %q, want %q", c.title, c.feedCategory, got, c.want)
		}
	}
}

func TestJoveoCategoriesAreVocabularyValues(t *testing.T) {
	for feed, cat := range joveoCategories {
		if !slices.Contains(vocab.CategoryValues, cat) {
			t.Errorf("%q maps to %q, not a vocab.CategoryValues member", feed, cat)
		}
	}
}
