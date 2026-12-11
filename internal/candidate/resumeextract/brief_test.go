package resumeextract

import (
	"reflect"
	"strings"
	"testing"

	"github.com/strelov1/freehire/internal/platform/json"
)

func TestBrief_DecodesYearsAsTextAndSanitizes(t *testing.T) {
	var b Brief
	raw := `{"first_name":"  Jane Doe ","headline":" Backend Engineer ","location":"Lisbon",` +
		`"total_years":"5.9 years","companies":["Acme"," acme ","","Globex","Initech","Umbrella","Hooli"]}`
	if err := json.Unmarshal([]byte(raw), &b); err != nil {
		t.Fatal(err)
	}
	b.Sanitize()
	if b.FirstName != "Jane" {
		t.Errorf("first_name = %q, want the first word only", b.FirstName)
	}
	if b.Headline != "Backend Engineer" || b.TotalYears != 5 {
		t.Errorf("headline/years = %q/%d, want trimmed and truncated", b.Headline, b.TotalYears)
	}
	if want := []string{"Acme", "Globex", "Initech", "Umbrella"}; !reflect.DeepEqual(b.Companies, want) {
		t.Errorf("companies = %v, want %v (distinct, non-empty, at most four)", b.Companies, want)
	}
}

func TestBrief_SanitizeBoundsUntrustedValues(t *testing.T) {
	b := Brief{Headline: strings.Repeat("x", 1000), TotalYears: 500}
	b.Sanitize()
	if len([]rune(b.Headline)) > maxHeadlineRunes || b.TotalYears != maxYears {
		t.Errorf("headline %d runes, years %d: want bounded", len([]rune(b.Headline)), b.TotalYears)
	}
	if b.Companies == nil {
		t.Error("companies = nil, want an empty list")
	}
}

func TestBriefSchema_AsksOnlyForTheBrief(t *testing.T) {
	s, err := briefRequestSchema()
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(s)
	var doc struct {
		Properties map[string]any `json:"properties"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	got := []string{}
	for k := range doc.Properties {
		got = append(got, k)
	}
	if len(got) != 5 {
		t.Fatalf("schema properties = %v, want the five Brief fields", got)
	}
	for _, contact := range []string{"email", "phone", "links", "full_name", "experience"} {
		if _, ok := doc.Properties[contact]; ok {
			t.Errorf("schema asks for %q", contact)
		}
	}
}
