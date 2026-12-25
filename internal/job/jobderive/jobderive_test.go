package jobderive

import (
	"reflect"
	"slices"
	"testing"

	"github.com/strelov1/freehire/internal/dict/normalize"
	"github.com/strelov1/freehire/internal/dict/vocab"
)

func TestDerive_SlugsAndFacets(t *testing.T) {
	got := Derive(Input{
		Title:       "Senior Go Developer",
		Company:     "Acme",
		Source:      "manual",
		ExternalID:  "https://acme.example/jobs/1",
		Location:    "Remote - Germany",
		Description: "We use Golang and PostgreSQL.",
	})

	wantSlug := normalize.JobSlug("Senior Go Developer", "Acme", "manual", "https://acme.example/jobs/1")
	if got.PublicSlug != wantSlug {
		t.Errorf("PublicSlug = %q, want %q", got.PublicSlug, wantSlug)
	}
	if got.CompanySlug != normalize.CompanySlug("Acme") {
		t.Errorf("CompanySlug = %q", got.CompanySlug)
	}
	if len(got.Countries) == 0 || got.Countries[0] != "de" {
		t.Errorf("Countries = %v, want [de ...]", got.Countries)
	}
	if !reflect.DeepEqual(got.Skills, []string{"go", "postgresql"}) {
		t.Errorf("Skills = %v, want [go postgresql]", got.Skills)
	}
	// No structured work mode supplied → the parser's hint (remote) is used.
	if got.WorkMode != "remote" {
		t.Errorf("WorkMode = %q, want remote (parsed)", got.WorkMode)
	}
}

// A structured work-mode signal from the caller (e.g. an ATS workplace-type enum)
// beats the free-text parser hint.
//
// The synthetic enrichment facets (posting language, employment type, education
// level, minimum experience) are derived from the title/description.
func TestDerive_SyntheticFacets(t *testing.T) {
	got := Derive(Input{
		Title:      "Backend Engineering Intern",
		Company:    "Acme",
		Source:     "manual",
		ExternalID: "1",
		Description: "We are looking for a motivated engineer to join our backend team " +
			"and build scalable services. A Bachelor's degree in Computer Science is " +
			"required, along with at least 3 years of hands-on programming experience. " +
			"Fluent English is required.",
	})
	if got.PostingLanguage != "en" {
		t.Errorf("PostingLanguage = %q, want en", got.PostingLanguage)
	}
	if got.EmploymentType != "internship" {
		t.Errorf("EmploymentType = %q, want internship", got.EmploymentType)
	}
	if got.EducationLevel != "bachelor" {
		t.Errorf("EducationLevel = %q, want bachelor", got.EducationLevel)
	}
	if got.EnglishLevel != "c1" {
		t.Errorf("EnglishLevel = %q, want c1", got.EnglishLevel)
	}
	if got.ExperienceYearsMin == nil || *got.ExperienceYearsMin != 3 {
		t.Errorf("ExperienceYearsMin = %v, want 3", got.ExperienceYearsMin)
	}
}

// A description stating none of the synthetic facets leaves them empty/nil — the
// derivation never guesses.
func TestDerive_SyntheticFacetsSilent(t *testing.T) {
	got := Derive(Input{
		Title:       "Engineer",
		Company:     "Acme",
		Source:      "manual",
		ExternalID:  "2",
		Description: "Join us.",
	})
	if got.EmploymentType != "" || got.EducationLevel != "" || got.EnglishLevel != "" || got.ExperienceYearsMin != nil {
		t.Errorf("expected silent facets, got type=%q edu=%q eng=%q exp=%v",
			got.EmploymentType, got.EducationLevel, got.EnglishLevel, got.ExperienceYearsMin)
	}
}

// A structured employment_type from the adapter takes precedence over the free-text
// jobfacts parse, mirroring the seniority/category precedence — the source's own
// value wins even when the description text would parse to something else.
func TestDerive_StructuredEmploymentTypeWins(t *testing.T) {
	got := Derive(Input{
		Title:          "Backend Engineering Intern", // jobfacts would parse "internship"
		Company:        "Acme",
		Source:         "manual",
		ExternalID:     "3",
		Description:    "An internship opportunity.",
		EmploymentType: "contract", // structured signal from the source
	})
	if got.EmploymentType != "contract" {
		t.Errorf("EmploymentType = %q, want contract (structured wins over jobfacts internship)", got.EmploymentType)
	}
}

func TestRetainEmploymentType(t *testing.T) {
	const disclaimer = "Salaries for part-time roles will be pro-rated based on number of hours regularly worked."
	cases := []struct {
		name, stored, title, desc, want string
	}{
		{"ats full time survives the pay policy", "full_time", "Manager", disclaimer, "full_time"},
		{"ats part time with no phrase is kept", "part_time", "Analyst", "Build the risk platform.", "part_time"},
		{"real part-time sentence is kept", "part_time", "Barista", "This is a part-time role, 20h/week. " + disclaimer, "part_time"},
		{"disclaimer-only part time is dropped", "part_time", "Manager", disclaimer, ""},
		{"german adverb-only internship is dropped", "internship", "Business Analyst (m/w/d)", "Bei uns kannst du intern aufzusteigen.", ""},
		{"german experience-only internship is dropped", "internship", "Business Analyst (m/w/d)", "Erfahrungen durch Praktika oder Werkstudentenjobs sind von Vorteil.", ""},
		{"real german internship is kept", "internship", "Praktikant (m/w/d)", "Wir bieten ein Praktikum an.", "internship"},
		{"ats internship with no phrase is kept", "internship", "Analyst", "Build the risk platform.", "internship"},
		{"empty stays empty", "", "Manager", disclaimer, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := RetainEmploymentType(c.stored, c.title, c.desc); got != c.want {
				t.Errorf("RetainEmploymentType(%q) = %q, want %q", c.stored, got, c.want)
			}
		})
	}
}

// Education and English level were the last two facets with no structured tier: both
// were always read out of the description by English-language matchers, so a platform
// that STATES them — Profession.hu publishes each as a closed picklist — had nowhere to
// put the answer. They now follow the same precedence as the four facets above.
func TestDerive_StructuredEducationAndEnglishLevelWin(t *testing.T) {
	got := Derive(Input{
		Title:      "Fejlesztő",
		Company:    "Acme",
		Source:     "profession",
		ExternalID: "4",
		// The description would parse to master and c1 on its own.
		Description:    "Master's degree required. Fluent English.",
		EducationLevel: "bachelor",
		EnglishLevel:   "b2",
	})
	if got.EducationLevel != "bachelor" {
		t.Errorf("EducationLevel = %q, want bachelor (structured wins over the master in the text)", got.EducationLevel)
	}
	if got.EnglishLevel != "b2" {
		t.Errorf("EnglishLevel = %q, want b2 (structured wins over the fluent in the text)", got.EnglishLevel)
	}
}

// A posting requires the lowest degree it names, and a picklist is one more naming: the
// description lowers a stated education level, never raises it.
func TestDerive_DescriptionLowersStatedEducation(t *testing.T) {
	cases := []struct{ name, stated, description, want string }{
		{"a lower alternative in the text", "master", "A Bachelor's or Master's degree in Business.", "bachelor"},
		{"a negated lower degree in the text", "master", "Master's degree required. We do not require a Bachelor's degree.", "master"},
		{"a degree-first negation in the text", "master", "Master's degree required. A bachelor's degree is not a requirement.", "master"},
		{"a higher degree in the text", "bachelor", "Master's degree required.", "bachelor"},
		{"no degree stated beside a degree in the text", "none", "Bachelor's degree required.", "none"},
		{"a text the matcher cannot read", "master", "Egyetemi végzettség szükséges.", "master"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := Derive(Input{
				Title:          "Fejlesztő",
				Company:        "Acme",
				Source:         "profession",
				ExternalID:     "6",
				Description:    c.description,
				EducationLevel: c.stated,
			})
			if got.EducationLevel != c.want {
				t.Errorf("EducationLevel = %q, want %q", got.EducationLevel, c.want)
			}
		})
	}
}

// The description stays the fallback: a source that states neither leaves both to the
// matchers, which is every adapter but one.
func TestDerive_EducationAndEnglishLevelFallBackToDescription(t *testing.T) {
	got := Derive(Input{
		Title:       "Developer",
		Company:     "Acme",
		Source:      "greenhouse",
		ExternalID:  "5",
		Description: "Bachelor's degree required. English at B2 level.",
	})
	if got.EducationLevel != "bachelor" {
		t.Errorf("EducationLevel = %q, want bachelor from the description", got.EducationLevel)
	}
	if got.EnglishLevel != "b2" {
		t.Errorf("EnglishLevel = %q, want b2 from the description", got.EnglishLevel)
	}
}

// A structured seniority from the source (e.g. a marketplace's grade field) wins
// over both the title dictionary and the description.
func TestDerive_StructuredSeniorityWins(t *testing.T) {
	got := Derive(Input{
		Title:       "Lead Backend Engineer", // title → lead
		Company:     "Acme",
		Source:      "getmatch",
		ExternalID:  "1",
		Seniority:   "senior", // structured source signal
		Description: "We want a junior to grow.",
	})
	if got.Seniority != "senior" {
		t.Errorf("Seniority = %q, want senior (structured source wins)", got.Seniority)
	}
}

// When the source carries no structured seniority, the dictionary fills it.
func TestDerive_DictionaryFillsSeniorityWhenSourceSilent(t *testing.T) {
	got := Derive(Input{
		Title:      "Lead Backend Engineer", // title → lead
		Company:    "Acme",
		Source:     "getmatch",
		ExternalID: "1",
	})
	if got.Seniority != "lead" {
		t.Errorf("Seniority = %q, want lead (dictionary fills when source silent)", got.Seniority)
	}
}

// A structured category from the source wins over the title dictionary; when the
// source is silent the dictionary fills it.
func TestDerive_StructuredCategoryWinsAndDictionaryFills(t *testing.T) {
	withSource := Derive(Input{
		Title:      "Backend Developer", // title → backend
		Company:    "Acme",
		Source:     "getmatch",
		ExternalID: "1",
		Category:   "data_engineering", // structured source signal
	})
	if withSource.Category != "data_engineering" {
		t.Errorf("Category = %q, want data_engineering (structured source wins)", withSource.Category)
	}

	silent := Derive(Input{
		Title:      "Backend Developer", // title → backend
		Company:    "Acme",
		Source:     "getmatch",
		ExternalID: "2",
	})
	if silent.Category != "backend" {
		t.Errorf("Category = %q, want backend (dictionary fills when source silent)", silent.Category)
	}
}

// A structured minimum-experience from the source wins over the jobfacts text
// parse; when the source is nil the text parse fills it.
func TestDerive_StructuredExperienceWinsAndTextFills(t *testing.T) {
	src := 7
	withSource := Derive(Input{
		Title:              "Dev",
		Company:            "Acme",
		Source:             "getmatch",
		ExternalID:         "1",
		ExperienceYearsMin: &src,
		Description:        "at least 3 years of experience required",
	})
	if withSource.ExperienceYearsMin == nil || *withSource.ExperienceYearsMin != 7 {
		t.Errorf("ExperienceYearsMin = %v, want 7 (structured source wins)", withSource.ExperienceYearsMin)
	}

	silent := Derive(Input{
		Title:       "Dev",
		Company:     "Acme",
		Source:      "getmatch",
		ExternalID:  "2",
		Description: "at least 3 years of experience required",
	})
	if silent.ExperienceYearsMin == nil || *silent.ExperienceYearsMin != 3 {
		t.Errorf("ExperienceYearsMin = %v, want 3 (text fills when source nil)", silent.ExperienceYearsMin)
	}
}

// Skills is a set: the structured source skills are UNIONED with the dictionary
// skills (deduped, sorted), neither replacing the other.
func TestDerive_SourceSkillsUnionWithDictionary(t *testing.T) {
	got := Derive(Input{
		Title:       "Dev",
		Company:     "Acme",
		Source:      "getmatch",
		ExternalID:  "1",
		Skills:      []string{"go"},              // structured source signal
		Description: "We use Kubernetes and Go.", // dictionary → go, kubernetes
	})
	if !reflect.DeepEqual(got.Skills, []string{"go", "kubernetes"}) {
		t.Errorf("Skills = %v, want [go kubernetes] (source ∪ dictionary, deduped+sorted)", got.Skills)
	}
}

func TestDeriveLearningDevelopmentSkills(t *testing.T) {
	got := Derive(Input{
		Title:       "LMS Administrator",
		Company:     "Acme",
		Source:      "greenhouse",
		ExternalID:  "1",
		Description: "You will own LMS administration and publish SCORM courses.",
	})
	for _, skill := range []string{"lms-administration", "scorm"} {
		if !slices.Contains(got.Skills, skill) {
			t.Errorf("Skills = %v, want %q", got.Skills, skill)
		}
	}
}

// The job's resolved category is passed into skilltag.Parse's category-scoped
// acronym tier (refine-ai-role-classification), so a bare "RAG" mention resolves
// to the "rag" skill on an AI-category job — closing the under-tagging gap the
// résumé-only acronym left on job postings. Input.Category is deliberately left
// empty here: the resolved category must come from the title dictionary
// (class.Category), the common real-world path since most sources carry no
// structured category signal — passing the raw in.Category instead of the
// resolved local would compile fine and pass a test that set Category directly,
// but silently miss this path.
func TestDerive_CategoryScopedAcronymFillsSkills(t *testing.T) {
	got := Derive(Input{
		Title:       "AI Engineer", // resolves to category ai_engineering via the title dictionary
		Company:     "Acme",
		Source:      "getmatch",
		ExternalID:  "1",
		Description: "Built RAG pipelines over pgvector.",
	})
	if got.Category != "ai_engineering" {
		t.Fatalf("Category = %q, want ai_engineering (test setup precondition)", got.Category)
	}
	if !slices.Contains(got.Skills, "rag") {
		t.Errorf("Skills = %v, want to contain \"rag\" (category-scoped RAG acronym)", got.Skills)
	}
}

// The category-scoped acronym tier only fires for categories on its own
// allow-list — a category outside ai_engineering/ml_ai must not tag bare "RAG",
// same as today.
func TestDerive_CategoryScopedAcronymDoesNotFireOutsideAllowList(t *testing.T) {
	got := Derive(Input{
		Title:       "Backend Engineer",
		Company:     "Acme",
		Source:      "getmatch",
		ExternalID:  "1",
		Category:    "backend",
		Description: "We report RAG status weekly.",
	})
	if slices.Contains(got.Skills, "rag") {
		t.Errorf("Skills = %v, must not contain \"rag\" for category backend", got.Skills)
	}
}

// TestDerive_CompanySlugStripsLegalForms pins that the catalogue's company key is
// normalize.CompanySlug, not normalize.Slug. This one line is the whole of duplicate class
// 1a: 4,149 folded groups covering 229,004 open jobs on prod are one employer written with
// and without its corporate form.
func TestDerive_CompanySlugStripsLegalForms(t *testing.T) {
	for company, want := range map[string]string{
		"RingCentral, Inc.":     "ringcentral",
		"Accenture GmbH":        "accenture",
		"Sun Technologies,Inc.": "sun-technologies",
		"Acme":                  "acme",
	} {
		got := Derive(Input{Title: "Engineer", Company: company, Source: "manual", ExternalID: "1"})
		if got.CompanySlug != want {
			t.Errorf("Derive(company=%q).CompanySlug = %q, want %q", company, got.CompanySlug, want)
		}
	}
}

// TestDerive_IsPure guards the reason class 1b resolves in pipeline.Runner and not here.
//
// Derive is the one derivation every write path shares — ingest, moderator authoring and
// Telegram all call it, which is what stops the deterministic facets diverging between them.
// It can only hold that position while it is a function of its input alone. Handing it a
// context would mean handing it a database, and the next caller would have to be able to fail.
func TestDerive_IsPure(t *testing.T) {
	fn := reflect.TypeOf(Derive)
	if got := fn.NumIn(); got != 1 {
		t.Fatalf("Derive takes %d arguments, want exactly 1 (Input) — a second argument is "+
			"almost certainly a context, and Derive must not be able to do I/O", got)
	}
	if got := fn.In(0); got != reflect.TypeOf(Input{}) {
		t.Errorf("Derive's argument is %v, want jobderive.Input", got)
	}
	if got := fn.NumOut(); got != 1 {
		t.Fatalf("Derive returns %d values, want exactly 1 (Derived) — it cannot fail, "+
			"because it does nothing that can", got)
	}
	if got := fn.Out(0); got != reflect.TypeOf(Derived{}) {
		t.Errorf("Derive returns %v, want jobderive.Derived", got)
	}
}

// Three producers write experience_years_min and each can overshoot on its own, so the
// bound sits where they converge rather than in any one of them. Both cases below are
// real prod rows from 2026-09-05.
func TestDerive_DropsImplausibleExperienceYears(t *testing.T) {
	years := func(n int) *int { return &n }

	t.Run("an internship does not inherit the company's age below the ceiling", func(t *testing.T) {
		d := Derive(Input{
			Title:  "Software Engineering Intern",
			Source: "manual", ExternalID: "6",
			Description: "X is an international company with 20+ years of experience in developing modems.",
		})
		if d.Seniority != "intern" {
			t.Errorf("Seniority = %q, want intern", d.Seniority)
		}
		if d.ExperienceYearsMin != nil {
			t.Errorf("ExperienceYearsMin = %d, want nil", *d.ExperienceYearsMin)
		}
	})

	// The ceiling still catches company histories with no explicit employer subject.
	t.Run("a company's age in the description is not read as a requirement", func(t *testing.T) {
		d := Derive(Input{
			Title:  "System Engineer",
			Source: "manual", ExternalID: "1",
			Description: "With over 40 years of semiconductor process control experience, " +
				"chipmakers around the world rely on KLA to solve really hard problems.",
		})
		if d.ExperienceYearsMin != nil {
			t.Errorf("ExperienceYearsMin = %d, want nil — 40 is the company's age, not a requirement",
				*d.ExperienceYearsMin)
		}
	})

	// A source adapter's structured field normally WINS over the text parse, so an
	// out-of-range value there reaches the column without the description saying
	// anything at all. Seven smartrecruiters postings stored 84 this way.
	t.Run("a structured signal past the ceiling is dropped too", func(t *testing.T) {
		d := Derive(Input{
			Title:  "Java Developer",
			Source: "smartrecruiters", ExternalID: "2",
			ExperienceYearsMin: years(84),
			Description:        "Build services.",
		})
		if d.ExperienceYearsMin != nil {
			t.Errorf("ExperienceYearsMin = %d, want nil — no career is 84 years long",
				*d.ExperienceYearsMin)
		}
	})

	// The whole tail above the ceiling is round — 30 (19,145 rows), 40, 50, 35, 45 —
	// because careers are not round and anniversaries are. Every sampled row at 30 is
	// the employer's age, on postings like these two.
	t.Run("an employer's anniversary is not a server's required experience", func(t *testing.T) {
		for _, tc := range []struct{ title, description string }{
			{"Dining Room Server", "As a family company, we can do things differently, and for " +
				"the past 30 years, our long-term commitment to team members has been unsurpassed."},
			{"Account Executive", "We have maintained an A+ rating from A.M. Best, the industry's " +
				"leading authority, for over 30 years."},
		} {
			d := Derive(Input{Title: tc.title, Source: "manual", ExternalID: "5", Description: tc.description})
			if d.ExperienceYearsMin != nil {
				t.Errorf("%s: ExperienceYearsMin = %d, want nil — that is the company's age",
					tc.title, *d.ExperienceYearsMin)
			}
		}
	})

	t.Run("a believable structured signal is kept", func(t *testing.T) {
		for _, n := range []int{0, 5, 18, 25, vocab.MaxExperienceYears} {
			d := Derive(Input{
				Title:  "Programme Director",
				Source: "manual", ExternalID: "3",
				ExperienceYearsMin: years(n),
				Description:        "Lead the programme.",
			})
			if d.ExperienceYearsMin == nil || *d.ExperienceYearsMin != n {
				t.Errorf("ExperienceYearsMin = %v for input %d, want it kept — postings really "+
					"do state 18 and 25", d.ExperienceYearsMin, n)
			}
		}
	})

	t.Run("a believable figure in the description is kept", func(t *testing.T) {
		d := Derive(Input{
			Title:  "Backend Engineer",
			Source: "manual", ExternalID: "4",
			Description: "We need 5+ years of Go experience.",
		})
		if d.ExperienceYearsMin == nil || *d.ExperienceYearsMin != 5 {
			t.Errorf("ExperienceYearsMin = %v, want 5", d.ExperienceYearsMin)
		}
	})
}

func TestDerive_ExplicitRemoteWorkFromHomeDenial(t *testing.T) {
	got := Derive(Input{Title: "Outside Sales", WorkMode: "remote", Description: "This is not a remote work-from-home role, and a reliable vehicle is required."})
	if got.WorkMode != "onsite" {
		t.Errorf("WorkMode = %q, want onsite", got.WorkMode)
	}
}

func TestDerive_StructuredGeographyShadow(t *testing.T) {
	for _, tc := range []struct {
		location                 string
		countries, regions, want []string
	}{
		{"Anywhere, USA", []string{"us"}, []string{"global", "north_america"}, []string{"north_america"}},
		{"Remote anywhere or On-site Prague", []string{"cz"}, []string{"global", "eu"}, []string{"eu", "global"}},
	} {
		t.Run(tc.location, func(t *testing.T) {
			got := Derive(Input{Title: "Backend Engineer", Location: tc.location, Countries: tc.countries, Regions: tc.regions})
			if !reflect.DeepEqual(got.Regions, tc.want) {
				t.Fatalf("regions = %v, want %v", got.Regions, tc.want)
			}
		})
	}
}

// A line that states only a worldwide scope is the posting's own reach; the adapter's
// country beside it is the employer's office (Workday, jobboardly), and a stored row's
// columns fed back by backfill-derive must not narrow it again. "Global" counts beside
// "remote".
func TestDerive_WorldwideLineBeatsStructuredCountry(t *testing.T) {
	for _, tc := range []struct {
		location           string
		countries, regions []string
	}{
		{"Worldwide", []string{"de"}, nil},
		{"Worldwide", []string{"de"}, []string{"eu"}},
		{"Remote / Worldwide", []string{"us"}, []string{"north_america"}},
		{"Remote, Worldwide", []string{"us"}, nil},
		{"Remote - World Wide", []string{"us"}, nil},
		{"World-Wide", []string{"us"}, nil},
		{"Global Remote", []string{"us"}, nil},
		{"Remote - Global", []string{"sg"}, []string{"apac"}},
		{"Remote (Global)", []string{"co"}, nil},
	} {
		t.Run(tc.location, func(t *testing.T) {
			got := Derive(Input{Title: "Backend Engineer", Location: tc.location, Countries: tc.countries, Regions: tc.regions})
			if !reflect.DeepEqual(got.Regions, []string{"global"}) || len(got.Countries) != 0 {
				t.Fatalf("countries = %v, regions = %v, want none and [global]", got.Countries, got.Regions)
			}
		})
	}
}

// A bare "Global" is also an employer's name or a headquarters label, so without "remote"
// beside it the adapter's country still pins the posting.
func TestDerive_BareGlobalLineYieldsToStructuredCountry(t *testing.T) {
	got := Derive(Input{Title: "Backend Engineer", Location: "Global", Countries: []string{"us"}})
	if !reflect.DeepEqual(got.Countries, []string{"us"}) || !reflect.DeepEqual(got.Regions, []string{"north_america"}) {
		t.Fatalf("countries = %v, regions = %v, want [us] and [north_america]", got.Countries, got.Regions)
	}
}

func TestDerive_NegativeStructuredExperience(t *testing.T) {
	n := -1
	got := Derive(Input{Title: "Backend Engineer", ExperienceYearsMin: &n})
	if got.ExperienceYearsMin != nil {
		t.Fatalf("experience = %v, want nil", *got.ExperienceYearsMin)
	}
}
