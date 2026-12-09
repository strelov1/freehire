package cv

import (
	"strings"
	"testing"
)

func TestSetMaxBulletsRejectsNonPositive(t *testing.T) {
	prev := MaxBullets
	t.Cleanup(func() { SetMaxBullets(prev) })

	SetMaxBullets(0)
	if MaxBullets != DefaultMaxBullets {
		t.Fatalf("MaxBullets = %d after SetMaxBullets(0), want DefaultMaxBullets %d", MaxBullets, DefaultMaxBullets)
	}
	SetMaxBullets(50)
	if MaxBullets != 50 {
		t.Fatalf("MaxBullets = %d, want 50", MaxBullets)
	}
}

func TestSanitizeBoundsStrings(t *testing.T) {
	doc := Document{
		Header: Header{
			FullName: strings.Repeat("a", maxNameRunes+50),
			Email:    strings.Repeat("c", maxEmailRunes+50),
			Phone:    strings.Repeat("d", maxPhoneRunes+50),
			Location: strings.Repeat("e", maxLocationRunes+50),
		},
		Summary: strings.Repeat("f", maxSummaryRunes+50),
	}
	doc.Sanitize()

	if got := len([]rune(doc.Header.FullName)); got > maxNameRunes {
		t.Errorf("FullName not bounded: %d runes", got)
	}
	if got := len([]rune(doc.Header.Email)); got > maxEmailRunes {
		t.Errorf("Email not bounded: %d runes", got)
	}
	if got := len([]rune(doc.Header.Phone)); got > maxPhoneRunes {
		t.Errorf("Phone not bounded: %d runes", got)
	}
	if got := len([]rune(doc.Header.Location)); got > maxLocationRunes {
		t.Errorf("Location not bounded: %d runes", got)
	}
	if got := len([]rune(doc.Summary)); got > maxSummaryRunes {
		t.Errorf("Summary not bounded: %d runes", got)
	}
}

func TestSanitizeCapsArrays(t *testing.T) {
	prev := MaxBullets
	SetMaxBullets(20)
	t.Cleanup(func() { SetMaxBullets(prev) })

	doc := Document{}
	for i := 0; i < MaxExperience+10; i++ {
		doc.Experience = append(doc.Experience, ExperienceItem{Role: "eng"})
	}
	for i := 0; i < MaxSkillGroups+10; i++ {
		doc.Skills = append(doc.Skills, SkillGroup{Group: "g", Items: []string{"go"}})
	}
	bullets := make([]string, MaxBullets+10)
	for i := range bullets {
		bullets[i] = "did a thing"
	}
	doc.Experience = append(doc.Experience, ExperienceItem{Role: "eng", Bullets: bullets})

	doc.Sanitize()

	if len(doc.Experience) > MaxExperience {
		t.Errorf("Experience not capped: %d", len(doc.Experience))
	}
	if len(doc.Skills) > MaxSkillGroups {
		t.Errorf("Skills not capped: %d", len(doc.Skills))
	}
	for _, e := range doc.Experience {
		if len(e.Bullets) > MaxBullets {
			t.Errorf("Bullets not capped: %d", len(e.Bullets))
		}
	}
}

func TestSanitizeDropsEmptyEntries(t *testing.T) {
	doc := Document{
		Experience: []ExperienceItem{
			{Role: "eng", Company: "acme"},
			{}, // wholly empty → dropped
		},
		Skills: []SkillGroup{
			{Group: "lang", Items: []string{"go", "", "  "}},
			{}, // empty → dropped
		},
		Languages: []Language{
			{Name: "English", Level: "C1"},
			{}, // empty → dropped
		},
	}
	doc.Sanitize()

	if len(doc.Experience) != 1 {
		t.Errorf("empty experience not dropped: %d", len(doc.Experience))
	}
	if len(doc.Skills) != 1 {
		t.Errorf("empty skill group not dropped: %d", len(doc.Skills))
	}
	if items := doc.Skills[0].Items; len(items) != 1 {
		t.Errorf("blank skill items not dropped: %v", items)
	}
	if len(doc.Languages) != 1 {
		t.Errorf("empty language not dropped: %d", len(doc.Languages))
	}
}

func TestSanitizeBoundsEducationProjectsAndCertifications(t *testing.T) {
	long := strings.Repeat("я", maxShortRunes+50)
	longBullet := strings.Repeat("ж", maxBulletRunes+50)
	doc := Document{
		Education: []EducationItem{
			{Institution: "  " + long + "  ", Degree: long, Field: " " + long},
			{Institution: "  MIT\n", Degree: "\tBSc  ", Field: "  CS "},
			{},
			{Institution: "   ", Degree: "\n\t", Field: " "},
		},
		Projects: []Project{
			{Name: long, Link: long, Bullets: []string{longBullet, "   ", "", "  kept  "}},
			{Name: "  padded  ", Link: "  github.com/ada/x  "},
			{},
			{Name: "  ", Link: "\t", Bullets: []string{"  ", ""}},
		},
		Certifications: []Certification{
			{Name: long, Issuer: " " + long + " "},
			{Name: "  CKA  ", Issuer: "\tCNCF "},
			{},
			{Name: " ", Issuer: "\n"},
		},
	}
	doc.Sanitize()

	if len(doc.Education) != 2 {
		t.Fatalf("education: blank entries not dropped, got %d entries: %+v", len(doc.Education), doc.Education)
	}
	if len(doc.Projects) != 2 {
		t.Fatalf("projects: blank entries not dropped, got %d entries: %+v", len(doc.Projects), doc.Projects)
	}
	if len(doc.Certifications) != 2 {
		t.Fatalf("certifications: blank entries not dropped, got %d entries: %+v", len(doc.Certifications), doc.Certifications)
	}

	runes := func(s string) int { return len([]rune(s)) }

	edu := doc.Education[0]
	for name, v := range map[string]string{"institution": edu.Institution, "degree": edu.Degree, "field": edu.Field} {
		if runes(v) != maxShortRunes {
			t.Errorf("education %s: %d runes, want clipped to %d", name, runes(v), maxShortRunes)
		}
	}
	if edu := doc.Education[1]; edu.Institution != "MIT" || edu.Degree != "BSc" || edu.Field != "CS" {
		t.Errorf("education not trimmed: %+v", edu)
	}

	proj := doc.Projects[0]
	if runes(proj.Name) != maxShortRunes || runes(proj.Link) != maxShortRunes {
		t.Errorf("project name/link: %d/%d runes, want clipped to %d", runes(proj.Name), runes(proj.Link), maxShortRunes)
	}
	if len(proj.Bullets) != 2 {
		t.Fatalf("project blank bullets not dropped: %q", proj.Bullets)
	}
	if runes(proj.Bullets[0]) != maxBulletRunes {
		t.Errorf("project bullet: %d runes, want clipped to %d", runes(proj.Bullets[0]), maxBulletRunes)
	}
	if proj.Bullets[1] != "kept" {
		t.Errorf("project bullet not trimmed: %q", proj.Bullets[1])
	}
	if p := doc.Projects[1]; p.Name != "padded" || p.Link != "github.com/ada/x" {
		t.Errorf("project not trimmed: %+v", p)
	}

	cert := doc.Certifications[0]
	if runes(cert.Name) != maxShortRunes || runes(cert.Issuer) != maxShortRunes {
		t.Errorf("certification name/issuer: %d/%d runes, want clipped to %d", runes(cert.Name), runes(cert.Issuer), maxShortRunes)
	}
	if c := doc.Certifications[1]; c.Name != "CKA" || c.Issuer != "CNCF" {
		t.Errorf("certification not trimmed: %+v", c)
	}
}

func TestSanitizeMargins(t *testing.T) {
	doc := Document{Margins: Margins{Top: 0, Right: 5.0, Bottom: 0.75, Left: -1.0}}
	doc.Sanitize()

	if doc.Margins.Top != 0.5 {
		t.Errorf("unset Top: got %v, want default 0.5", doc.Margins.Top)
	}
	if doc.Margins.Right != 1.5 {
		t.Errorf("over-max Right: got %v, want clamped 1.5", doc.Margins.Right)
	}
	if doc.Margins.Bottom != 0.75 {
		t.Errorf("in-range Bottom: got %v, want unchanged 0.75", doc.Margins.Bottom)
	}
	if doc.Margins.Left != 0.25 {
		t.Errorf("negative Left: got %v, want clamped 0.25", doc.Margins.Left)
	}

	below := Document{Margins: Margins{Top: 0.1, Right: 0.1, Bottom: 0.1, Left: 0.1}}
	below.Sanitize()
	if below.Margins.Top != 0.25 {
		t.Errorf("below-min Top: got %v, want clamped 0.25", below.Margins.Top)
	}
}

// A zero style value means "inherit from the template", so — unlike a margin — it must
// survive Sanitize untouched. Clamping it up to the lower bound would rewrite every CV in
// the database to the minimum type size on its next save, which is why this is its own test
// rather than a case inside TestSanitizeStyle.
func TestSanitizeStyleLeavesUnsetValuesUnset(t *testing.T) {
	doc := Document{Style: Style{FontSize: 0, LineHeight: 0}}
	doc.Sanitize()

	if doc.Style.FontSize != 0 {
		t.Errorf("unset FontSize: got %v, want 0 (inherit from the template)", doc.Style.FontSize)
	}
	if doc.Style.LineHeight != 0 {
		t.Errorf("unset LineHeight: got %v, want 0 (inherit from the template)", doc.Style.LineHeight)
	}
}

func TestSanitizeStyle(t *testing.T) {
	tests := []struct {
		name                  string
		in                    Style
		wantSize, wantLeading float64
	}{
		{"over-max font size", Style{FontSize: 30.0}, 12.0, 0},
		{"below-min font size", Style{FontSize: 4.0}, 8.5, 0},
		{"font size rounds to the nearest half point", Style{FontSize: 10.3}, 10.5, 0},
		{"in-range font size is left alone", Style{FontSize: 11.0}, 11.0, 0},
		{"negative font size clamps to the minimum", Style{FontSize: -2.0}, 8.5, 0},
		{"over-max line height", Style{LineHeight: 2.0}, 0, 0.9},
		{"below-min line height", Style{LineHeight: 0.05}, 0, 0.3},
		{"in-range line height is left alone", Style{LineHeight: 0.55}, 0, 0.55},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			doc := Document{Style: tt.in}
			doc.Sanitize()
			if doc.Style.FontSize != tt.wantSize {
				t.Errorf("FontSize: got %v, want %v", doc.Style.FontSize, tt.wantSize)
			}
			if doc.Style.LineHeight != tt.wantLeading {
				t.Errorf("LineHeight: got %v, want %v", doc.Style.LineHeight, tt.wantLeading)
			}
		})
	}
}

func TestEmptyDocumentIsSanitizeStable(t *testing.T) {
	doc := EmptyDocument()
	before := doc
	doc.Sanitize()
	if !equalDocument(before, doc) {
		t.Errorf("EmptyDocument mutated by Sanitize:\nbefore=%+v\nafter=%+v", before, doc)
	}
}

// equalDocument is a shallow structural compare good enough for the empty case
// (all slices nil, all strings empty).
func equalDocument(a, b Document) bool {
	return a.Header.FullName == b.Header.FullName &&
		a.Header.Email == b.Header.Email &&
		a.Header.Phone == b.Header.Phone &&
		a.Header.Location == b.Header.Location &&
		len(a.Header.Links) == len(b.Header.Links) &&
		a.Summary == b.Summary &&
		len(a.Experience) == len(b.Experience) &&
		len(a.Education) == len(b.Education) &&
		len(a.Skills) == len(b.Skills) &&
		len(a.Languages) == len(b.Languages) &&
		len(a.Projects) == len(b.Projects) &&
		len(a.Certifications) == len(b.Certifications)
}
