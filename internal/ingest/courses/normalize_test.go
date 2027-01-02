package courses

import (
	"strings"
	"testing"
)

func TestWorkloadHours(t *testing.T) {
	for text, want := range map[string]float64{
		"1 hour 30 minutes":               1.5,
		"2 hours":                         2,
		"About 7.5 hours (about 2 weeks)": 7.5,
		// Kept to the minute: the page words a course under an hour in minutes.
		"20 minutes":                  0.33,
		"45 minutes":                  0.75,
		"106 minutes":                 1.77,
		"Approximately 91 minutes":    1.52,
		"4h 30m":                      4.5,
		"1h 49m,  less than one week": 1.82,
		"3 Hours.":                    3,
		"5 Horas":                     5,
		"2 heures":                    2,
		"1 hour and 15 mins":          1.25,
		// No total stated: a range, a rate per week, or prose.
		"4 weeks of study, 2-4 hours a week": 0,
		"4-8 hours/week":                     0,
		"1-2 hours":                          0,
		"30 mins/week":                       0,
		"2 weeks":                            0,
		"Around 4 hours of videos in total, plus a project": 0,
		"":        0,
		"0 hours": 0,
	} {
		got := workloadHours(text)
		switch {
		case want == 0 && got != nil:
			t.Errorf("%q = %v, want unknown", text, *got)
		case want != 0 && (got == nil || *got != want):
			t.Errorf("%q = %v, want %v", text, got, want)
		}
	}
}

func TestSlug(t *testing.T) {
	a, b := Slug("coursera", "1", "Intro to Go"), Slug("mit-learn", "1", "Intro to Go")
	if a == b || !strings.HasPrefix(a, "intro-to-go-") {
		t.Errorf("%q %q", a, b)
	}
	if s := Slug("coursera", "2", strings.Repeat("word ", 40)); len(s) > maxSlugBase+9 {
		t.Errorf("long title: %q", s)
	}
	if s := Slug("coursera", "3", "!!!"); !strings.HasPrefix(s, "course-") {
		t.Errorf("no title: %q", s)
	}
}

func TestLanguage(t *testing.T) {
	for in, want := range map[string]string{"en": "en", "en-us": "en", "pt-BR": "pt", "zh_CN": "zh", "": "", "english": ""} {
		if got := primaryLanguage(in); got != want {
			t.Errorf("%q = %q, want %q", in, got, want)
		}
	}
}

func TestSearchText(t *testing.T) {
	for in, want := range map[string]string{
		"C# basics": "csharp basics", "c++": "cpp", "F#  intro": "fsharp intro",
		`"machine learning" -java`: `"machine learning" -java`, "a+ exam": "a+ exam", "": "",
	} {
		if got := SearchText(in); got != want {
			t.Errorf("%q = %q, want %q", in, got, want)
		}
	}
}

// Postgres reads "C#" and "C++" as "c", so they are searched as their skill slug, inside
// whatever quoting or negation the visitor typed.
func TestSearchTextKeepsPunctuatedSkills(t *testing.T) {
	for in, want := range map[string]string{
		"C#":                "csharp",
		"  c++   basics ":   "cpp basics",
		`"C++"`:             `"cpp"`,
		"python -C++":       "python -cpp",
		`"modern C++ tips"`: `"modern cpp tips"`,
		`-"F#"`:             `-"fsharp"`,
		`"a+ exam"`:         `"a+ exam"`,
		"C++17 basics":      "cpp17 basics",
		"C++: Advanced":     "cpp: Advanced",
		"c/c++":             "c cpp",
		"python -C/C++":     "python -c -cpp",
		"学习C++":             "学习cpp",
		"topic#1":           "topic#1",
		"kubernetes":        "kubernetes",
	} {
		if got := SearchText(in); got != want {
			t.Errorf("SearchText(%q) = %q, want %q", in, got, want)
		}
	}
}

// A long query is cut at a word boundary: half a word matches nothing.
func TestSearchQueryDropsAHalfWord(t *testing.T) {
	for _, tc := range []struct {
		in    string
		limit int
		want  string
	}{
		{"deep learning", 20, "deep learning"},
		{"deep learning", 13, "deep learning"},
		{"deep learning", 10, "deep"},
		{"deep learning", 5, "deep"},
		{"deep learning", 4, "deep"},
		{"kubernetes", 4, "kube"},
		{"  машинное обучение ", 12, "машинное"},
	} {
		if got := BoundQuery(tc.in, tc.limit); got != tc.want {
			t.Errorf("BoundQuery(%q, %d) = %q, want %q", tc.in, tc.limit, got, tc.want)
		}
	}
}
