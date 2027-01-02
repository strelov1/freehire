package courses

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/strelov1/freehire/internal/platform/json"
)

// fakeClient serves testdata files by a fragment of the URL, first match wins.
type fakeClient struct {
	t      *testing.T
	routes [][2]string // URL fragment, file
	hits   []string
}

func (f *fakeClient) GetJSON(_ context.Context, url string, v any) error {
	f.hits = append(f.hits, url)
	for _, r := range f.routes {
		if !strings.Contains(url, r[0]) {
			continue
		}
		b, err := os.ReadFile("testdata/" + r[1]) //nolint:gosec // a fixture name from the test table
		if err != nil {
			f.t.Fatal(err)
		}
		return json.Unmarshal(b, v)
	}
	return errors.New("no fixture for " + url)
}

func fetch(t *testing.T, src Source) map[string]Course {
	t.Helper()
	list, err := src.Fetch(context.Background())
	if err != nil {
		t.Fatalf("%s: %v", src.Provider(), err)
	}
	out := map[string]Course{}
	for _, c := range list {
		out[c.ExternalID] = c
	}
	return out
}

func microsoftClient(t *testing.T) *fakeClient {
	t.Helper()
	return &fakeClient{t: t, routes: [][2]string{
		{"type=certifications", "microsoft_certifications.json"},
		{"type=courses", "microsoft_catalog.json"},
	}}
}

func TestMicrosoft(t *testing.T) {
	got := fetch(t, newMicrosoft(microsoftClient(t)))
	if len(got) != 3 {
		t.Fatalf("got %d courses, want 3", len(got))
	}
	path := got["learn.languages.fsharp-first-steps"]
	if path.Title != "Take your first steps with F#" || path.Organization != "Microsoft" ||
		path.Level != LevelBeginner || path.Language != "en" {
		t.Errorf("learning path: %+v", path)
	}
	if path.URL != "https://learn.microsoft.com/en-us/training/paths/fsharp-first-steps/" {
		t.Errorf("url keeps no tracking parameter: %q", path.URL)
	}
	if path.DurationHours == nil || *path.DurationHours != 1.7 {
		t.Errorf("102 minutes: %v", path.DurationHours)
	}
	if path.IsFree == nil || !*path.IsFree {
		t.Errorf("a learning path is free: %v", path.IsFree)
	}
	if len(path.Certifications) != 0 {
		t.Errorf("a path no certification names has none: %v", path.Certifications)
	}
	if !slices.Contains(path.Skills, "fsharp") {
		t.Errorf("skills: %v", path.Skills)
	}
}

func TestMicrosoftCertificationsComeFromItsOwnLinks(t *testing.T) {
	got := fetch(t, newMicrosoft(microsoftClient(t)))
	want := []string{"azure-solutions-architect"}
	// Named by the certification's study guide, and in the study guide of another
	// certification's exam, which the catalog lists under no certification.
	both := []string{"azure-administrator", "azure-solutions-architect"}
	if c := got["learn.wwl.microsoft-azure-architect-design-prerequisites"]; !slices.Equal(c.Certifications, both) {
		t.Errorf("study guide path: %v", c.Certifications)
	}
	// Named by the certification's exam.
	c := got["course.az-305t00"]
	if !slices.Equal(c.Certifications, want) {
		t.Errorf("exam course: %v", c.Certifications)
	}
	if c.IsFree != nil {
		t.Errorf("the catalog prices no instructor-led course: %v", *c.IsFree)
	}
	if c.DurationHours == nil || *c.DurationHours != 96 || c.Level != LevelAdvanced {
		t.Errorf("course: %+v", c)
	}
	if strings.Contains(c.Summary, "<") {
		t.Errorf("summary is plain text: %q", c.Summary)
	}
}

func TestMIT(t *testing.T) {
	client := &fakeClient{t: t, routes: [][2]string{
		{"offset=100", "mit_page2.json"},
		{"api.learn.mit.edu", "mit_page1.json"},
	}}
	got := fetch(t, newMIT(client, 0))
	if len(got) != 2 || len(client.hits) != 2 {
		t.Fatalf("got %d courses in %d requests, want 2 in 2 (the test-mode one dropped)", len(got), len(client.hits))
	}
	if !strings.Contains(client.hits[0], "sortby=id") {
		t.Errorf("pages need a stable order: %s", client.hits[0])
	}
	c := got["2737"]
	if c.Organization != "MITx" || c.IsFree == nil || !*c.IsFree || c.Language != "en" || c.Level != "" {
		t.Errorf("mitx: %+v", c)
	}
	if c.DurationHours == nil || *c.DurationHours != 30 {
		t.Errorf("6 weeks of 5 hours: %v", c.DurationHours)
	}
	if p := got["2683"]; p.Organization != "MIT xPRO" || p.IsFree == nil || *p.IsFree || p.DurationHours != nil {
		t.Errorf("xpro: %+v", p)
	}
}

func TestCoursera(t *testing.T) {
	client := &fakeClient{t: t, routes: [][2]string{
		{"start=1000", "coursera_page2.json"},
		{"start=0", "coursera_page1.json"},
	}}
	got := fetch(t, newCoursera(client, 0))
	if len(got) != 3 {
		t.Fatalf("got %d courses, want 3 over two pages", len(got))
	}
	c := got["vLNth8slEfGf_RL_5W_m-Q"]
	if c.URL != "https://www.coursera.org/learn/secure-repeatable-delivery-with-terraform-and-vault" ||
		c.Organization == "" || c.Language != "en" || c.IsFree != nil || c.Level != "" {
		t.Errorf("course: %+v", c)
	}
	if c.DurationHours == nil || *c.DurationHours != 7.5 || !slices.Contains(c.Skills, "terraform") {
		t.Errorf("duration and skills: %+v", c)
	}
	if p := got["Zu4U6Dh2Ee-hvAr_8yolJQ"]; p.Language != "pt" || p.DurationHours != nil {
		t.Errorf("pt-BR, no workload: %+v", p)
	}
}

// An answer that is not the whole catalogue is an error: writing it as whole would let
// the sweep close what it left out, or wipe the certification links.
func TestPartialAnswersFail(t *testing.T) {
	for name, src := range map[string]Source{
		"microsoft without certifications": newMicrosoft(&fakeClient{t: t, routes: [][2]string{
			{"type=certifications", "empty.json"}, {"type=courses", "microsoft_catalog.json"},
		}}),
		"microsoft without a catalog": newMicrosoft(&fakeClient{t: t, routes: [][2]string{
			{"type=certifications", "microsoft_certifications.json"}, {"type=courses", "empty.json"},
		}}),
		// One page of three rows only: its count says three, the next page is gone.
		"mit short of its count": newMIT(&fakeClient{t: t, routes: [][2]string{
			{"offset=100", "empty.json"}, {"api.learn.mit.edu", "mit_page1.json"},
		}}, 0),
		"coursera short of its total": newCoursera(&fakeClient{t: t, routes: [][2]string{
			{"start=1000", "empty.json"}, {"start=0", "coursera_page1.json"},
		}}, 0),
	} {
		if list, err := src.Fetch(context.Background()); err == nil {
			t.Errorf("%s: got %d courses and no error", name, len(list))
		}
	}
}
