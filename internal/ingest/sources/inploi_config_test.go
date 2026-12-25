package sources

import (
	"context"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/strelov1/freehire/internal/platform/json"
)

func TestInploiReadsStructuredSearchCredentials(t *testing.T) {
	fixture := inploiSearchFixture(t, "pk_live_example_key_1", "248")
	fake := &inploiFake{pages: map[string]string{inploiSearchURL("compass"): fixture}, final: map[string]string{inploiSearchURL("compass"): "https://jobs.compass-group.co.uk/search"}}
	key, filters, host, err := (inploi{http: fake}).creds(context.Background(), "compass")
	if err != nil || key != "pk_live_example_key_1" || host != "jobs.compass-group.co.uk" ||
		!maps.EqualFunc(filters, inploiFilters{"segment_ids": {"248"}}, slices.Equal) {
		t.Fatalf("credentials=%q/%v host=%q err=%v", key, filters, host, err)
	}
}

func TestInploiRejectsUnrelatedOrIncompleteSearchConfig(t *testing.T) {
	for _, tc := range []struct {
		name, old   string
		replacement any
	}{
		{"missing default filter", "defaultFilters", "otherFilters"},
		{"wrong filter type", "248", true},
		{"numeric value is not a string", "248", 248},
		{"empty value", "248", ""},
		{"missing page schema", "page", "otherPage"},
		{"missing SDK schema", "sdk", "otherSDK"},
		{"invalid key", "pk_test_inploi_fixture_123456", "invalid"},
		{"wrong key property", "apiKey", "secretKey"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture := inploiMutateFixture(t, tc.old, tc.replacement)
			fake := &inploiFake{pages: map[string]string{inploiSearchURL("compass"): fixture}, final: map[string]string{inploiSearchURL("compass"): "https://jobs.compass-group.co.uk/search"}}
			if _, _, _, err := (inploi{http: fake}).creds(context.Background(), "compass"); err == nil {
				t.Fatal("invalid config accepted")
			}
		})
	}
}

// The employer's key without a filter also lists what the site hides.
func TestInploiRefusesAnEmptyDefaultFilter(t *testing.T) {
	const filter = `{\"_45\":56}`
	fixture := inploiSearchFixture(t, "pk_live_example_key_1", "248")
	if strings.Count(fixture, filter) != 1 {
		t.Fatal("the fixture's default filter moved")
	}
	fake := inploiOne(t, `{"data":[],"pagination":{"total":0,"current_page":1,"last_page":1}}`)
	fake.pages[inploiSearchURL("compass")] = strings.Replace(fixture, filter, `{}`, 1)
	if _, err := NewInploi(fake).Fetch(context.Background(), CompanyEntry{Board: "compass"}); err == nil {
		t.Error("a search page that starts from no filter was read")
	}
}

// The site searches by whatever its page names as the default filter: Oxford Health's is not a
// segment.
func TestInploiSendsThePagesDefaultFilter(t *testing.T) {
	fixture := strings.ReplaceAll(inploiSearchFixture(t, "pk_live_example_key_1", "false"), "segment_ids", "custom_data.is_internal")
	fake := inploiOne(t, `{"data":[],"pagination":{"total":0,"current_page":1,"last_page":1}}`)
	fake.pages[inploiSearchURL("nhs-oxford")] = fixture
	if _, err := NewInploi(fake).Fetch(context.Background(), CompanyEntry{Board: "nhs-oxford"}); err != nil {
		t.Fatal(err)
	}
	if got := fake.query.Get("filters[custom_data.is_internal][0]"); got != "false" || fake.query.Has("filters[segment_ids][0]") {
		t.Errorf("query = %v, want the page's own default filter alone", fake.query)
	}
}

func inploiSearchFixture(t *testing.T, key, segment string) string {
	t.Helper()
	fixture := inploiMutateFixture(t, "pk_test_inploi_fixture_123456", key)
	return strings.ReplaceAll(fixture, `\"248\"`, `\"`+segment+`\"`)
}

func inploiMutateFixture(t *testing.T, old string, replacement any) string {
	t.Helper()
	b, err := os.ReadFile("testdata/inploi/compass-search-stream.html")
	if err != nil {
		t.Fatal(err)
	}
	const prefix = "window.__reactRouterContext.streamController.enqueue("
	text := string(b)
	at := strings.Index(text, prefix)
	var payload string
	if err := json.NewDecoder(strings.NewReader(text[at+len(prefix):])).Decode(&payload); err != nil {
		t.Fatal(err)
	}
	var table []json.RawMessage
	if err := json.Unmarshal([]byte(payload), &table); err != nil {
		t.Fatal(err)
	}
	for i, cell := range table {
		var value string
		if json.Unmarshal(cell, &value) == nil && value == old {
			table[i], err = json.Marshal(replacement)
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	encoded, err := json.Marshal(table)
	if err != nil {
		t.Fatal(err)
	}
	quoted, err := json.Marshal(string(encoded))
	if err != nil {
		t.Fatal(err)
	}
	return "<script>" + prefix + string(quoted) + ");</script>"
}
