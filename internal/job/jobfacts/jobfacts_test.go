package jobfacts

import (
	"slices"
	"strings"
	"testing"

	"github.com/strelov1/freehire/internal/dict/vocab"
)

func TestEmploymentType(t *testing.T) {
	cases := []struct {
		name, title, desc, want string
	}{
		{"unstated -> empty", "Software Engineer", "Build great things.", ""},
		{"internship", "Software Engineering Intern", "A summer internship program.", "internship"},
		{"intern word not internal", "Engineer", "Work on internal international internet tools.", ""},
		{"part time", "Barista", "This is a part-time role, 20h/week.", "part_time"},
		{"pay policy is not the schedule", "Manager, Capital Data Analytics", "Salaries for part-time roles will be pro-rated based on number of hours regularly worked.", ""},
		{"pay policy does not hide a real part-time role", "Barista", "This is a part-time role, 20h/week. Salaries for part-time roles will be pro-rated.", "part_time"},
		{"part-time title survives the pay policy", "Part-time Analyst", "Salaries for part-time roles will be pro-rated based on hours regularly worked.", "part_time"},
		{"singular part-time role with prorated pay still counts", "Clerk", "This part-time role is paid a pro-rated salary.", "part_time"},
		{"agreement contract is not an employment type", "Manager", "A recruiting agency must have an executed agency agreement contract for service.", ""},
		{"contract position still counts beside the agreement boilerplate", "Dev", "12-month contract position. Agency agreement contract for service.", "contract"},
		{"bmo salary policy and recruiter note state no schedule", "Manager, Capital Data Analytics", "Salaries for part-time roles will be pro-rated based on number of hours regularly worked. A recruiting agency must first have a valid, written and fully executed agency agreement contract for service to submit resumes.", ""},
		{"contract", "Consultant", "6-month contract, fixed-term engagement.", "contract"},
		{"contractor", "Dev", "We hire a contractor for this.", "contract"},
		{"freelance", "Designer", "Freelance, remote.", "contract"},
		{"temporary -> contract", "Picker", "Temporary seasonal position.", "contract"},
		{"1099 -> contract", "Dev", "This is a 1099 position.", "contract"},
		{"c2c -> contract", "Dev", "Open to C2C candidates.", "contract"},
		{"corp-to-corp -> contract", "Dev", "W2 or corp-to-corp accepted.", "contract"},
		{"corp to corp spaced -> contract", "Dev", "Corp to corp engagement.", "contract"},
		// b2b/c2c are business-model prose far more often than an employment type, so the
		// bare token must not override an explicit full-time or mislabel an ordinary posting.
		{"b2b saas business model does not beat full-time", "Backend Engineer", "We build B2B SaaS for enterprises. Full-time, permanent.", "full_time"},
		{"b2b product prose is not contract", "Engineer", "Join us building a b2b product for enterprises.", ""},
		{"c2c marketplace is not contract", "Engineer", "We run a C2C marketplace for hobbyists.", ""},
		{"full time", "Engineer", "Full-time, permanent position.", "full_time"},
		{"full-time pay policy is not the schedule", "Manager", "Salaries for full-time roles are not pro-rated. Salaries for part-time roles will be pro-rated.", ""},
		{"real full-time survives the pay policy", "Engineer", "This is a full-time role. Salaries for full-time roles are not pro-rated.", "full_time"},
		{"full-time title survives the pay policy", "Full-time Analyst", "Salaries for full-time employees will not be pro-rated.", "full_time"},
		{"permanent employees pay policy is not the schedule", "Manager", "Pay for permanent employees is not pro-rated.", ""},
		{"permanent resident is not full-time", "Engineer", "Applicants must be a permanent resident or a citizen.", ""},
		{"permanent resident status is not full-time", "Engineer", "Applicants must hold permanent resident status.", ""},
		{"permanent status is the schedule", "Engineer", "This role is permanent status.", "full_time"},
		{"permanent position still counts beside residency", "Engineer", "Permanent position. Applicants must be a permanent resident.", "full_time"},
		{"contract for service is the arrangement", "Dev", "Engaged on a contract for service.", "contract"},
		{"temporary visa is not a contract", "Engineer", "We do not sponsor a temporary visa.", ""},
		{"temporary housing is not a contract", "Engineer", "Temporary housing for the first month.", ""},
		{"breach of contract is not an employment type", "Counsel", "You will advise on breach of contract claims.", ""},
		{"contract law is not an employment type", "Counsel", "Background in contract law is required.", ""},
		{"real contract survives the legal boilerplate", "Dev", "12-month contract position. You will advise on breach of contract claims.", "contract"},
		{"internship beats full-time", "Intern", "A full-time internship for students.", "internship"},
		{"fellowship", "Postdoctoral Fellowship, Applied Data Science", "Join our research team as a fellow.", "fellowship"},
		{"fellowship beats contract", "PhD Fellowship", "A 3-year fixed-term fellowship position.", "fellowship"},
		{"fellowship manager is staff, not fellowship", "Fellowship Manager, Anywhere", "Runs our fellowship program full-time.", "full_time"},
		{"fellowship program coordinator is staff", "Fellowship Program Coordinator", "Coordinates the fellowship program.", ""},
		// French contract labels (2026-10-28, over the French crawl).
		{"cdi", "Développeur Python F/H", "Modalités du poste : poste en CDI, à pourvoir à Rennes.", "full_time"},
		{"cdd", "Conseiller de vente H/F - CDD 35H", "Rejoignez notre boutique.", "contract"},
		{"interim", "Charpentier H/F", "Dans le cadre d'une mission d'intérim, renouvelable.", "contract"},
		{"cdd beats a cdi in prose", "Vendeur H/F", "CDD de 3 mois pouvant déboucher sur un CDI.", "contract"},
		{"part-time label", "Vendeur(se)", "Type d'emploi : CDI à temps partiel, 25h.", "part_time"},
		{"part-time title", "Épicerie Commis temps partiel jour", "Rejoignez l'équipe.", "part_time"},
		{"full-time label", "Agent d'accueil", "Type d'emploi : Temps plein.", "full_time"},
		{"part-time in a perks list is no contract", "Collaborateur comptable", "Organisation autonome (télétravail, forfait jours, temps partiel…).", ""},
		{"stage title", "Stage - Assistant(e) Communication Interne H/F", "Rejoignez l'équipe.", "internship"},
		{"alternance title", "Gestionnaire de Paie en alternance F/H", "Un contrat sur 2 ans.", "internship"},
		{"apprenticeship contract", "Assistant comptable", "Un(e) assistant(e) en contrat d'apprentissage, BTS CG.", "internship"},
		{"internship beats cdi", "Stagiaire Data F/H", "Stage de 6 mois, possibilité de CDI ensuite.", "internship"},
		// The trainee words in a body are about everything else.
		{"experience counting alternance", "Ingénieur PLM (H/F)", "Expérience de 3 ans minimum (alternance comprise).", ""},
		{"supervising trainees", "Technicien de laboratoire", "Capacité à encadrer des stagiaires.", ""},
		{"machine learning", "Data Scientist", "Connaissances en apprentissage automatique.", ""},
		{"english stage", "Account Executive - Early Stage", "Join an early-stage startup.", ""},
		{"stage manager", "Stage Manager", "Run the theatre's productions.", ""},
		{"stage director", "Stage Director", "Direct the season's productions.", ""},
		{"machine learning title", "Ingénieur en apprentissage automatique", "Concevoir des modèles.", ""},
		{"stage conventionne", "Assistant marketing", "Stage conventionné, 6 mois.", "internship"},
		{"curly apostrophe title", "Assistant en stage d’hiver", "Rejoignez l'équipe.", "internship"},
		{"hyphenated hours label", "Vendeur", "Contrat : CDI - temps partiel.", "part_time"},
		{"title contract beats the employer's other roles", "Développeur en CDI", "Notre agence recrute en CDD et en intérim.", "full_time"},
		{"title hours beat other prose", "Vendeur temps plein", "Nous avons aussi un poste à temps partiel.", "full_time"},
		{"fellowship mention far from staff word still counts", "AI Policy Fellowship", strings.Repeat("Research the impact of AI governance policy. ", 20) + "Reports to the Program Manager.", "fellowship"},
		// German: "intern" is an adverb (internal/internally) as often as a trainee,
		// and praktik*/werkstudent* in a requirements line describe the candidate's
		// past experience, not this role.
		{"german intern aufzusteigen is not an internship", "Business Analyst (m/w/d)", "Du hast ein abgeschlossenes Studium. Bei uns kannst du intern aufzusteigen.", ""},
		{"german intern weiterzuentwickeln is not an internship", "Business Analyst (m/w/d)", "Wir bieten dir die Möglichkeit, dich intern weiterzuentwickeln.", ""},
		{"german intern und extern is not an internship", "Consultant (m/w/d)", "Du berätst unsere Kunden intern und extern.", ""},
		{"german intern wie extern is not an internship", "Consultant (m/w/d)", "Die Stelle wird intern wie extern ausgeschrieben.", ""},
		{"german experience through praktika is not the role", "Business Analyst (m/w/d)", "Erste Erfahrungen durch Praktika oder Werkstudentenjobs sind von Vorteil. Ein abgeschlossenes Studium ist erforderlich.", ""},
		{"german praktika oder werkstudent list is past experience", "Analyst (m/w/d)", "Praktika oder Werkstudentenjobs sind ein Plus.", ""},
		{"german experience phrase does not beat full-time", "Business Analyst (m/w/d)", "Erste Erfahrungen durch Praktika oder Werkstudentenjobs sind von Vorteil. This is a full-time position.", "full_time"},
		{"german experience through praktika und werkstudent", "Business Analyst (m/w/d)", "Erfahrungen durch Praktika und Werkstudentenjobs sind von Vorteil.", ""},
		{"german praktikable is feasible, not an internship", "Software Engineer", "Wir entwickeln praktikable Lösungen. Full-time.", "full_time"},
		{"german praktikabilitaet is not an internship", "Engineer", "Praktikabilität steht bei uns im Vordergrund.", ""},
		{"german experience gained as werkstudent is the role", "Marketing Assistenz", "Du sammelst Erfahrung als Werkstudent in unserem Team.", "internship"},
		{"german supervising praktikanten is a staff duty", "Teamleiter (m/w/d)", "Du betreust unsere Praktikanten. This is a full-time position.", "full_time"},
		{"german betreuung of werkstudenten is a staff duty", "Teamleiter (m/w/d)", "Die Betreuung unserer Werkstudenten gehört zu deinen Aufgaben.", ""},
		{"german erfahrung als werkstudent requirement is not the role", "Business Analyst (m/w/d)", "Erfahrung als Werkstudent ist von Vorteil.", ""},
		{"german praktikum with betreuung stays an offer", "Studentische Hilfskraft", "Wir bieten ein Praktikum mit persönlicher Betreuung.", "internship"},
		{"german als praktikant body role", "Vertriebsassistenz", "Als Praktikant unterstützt du unser Team.", "internship"},
		{"german trainee pair as employment type is the role", "Marketing Assistenz", "Beschäftigungsart: Praktikum oder Werkstudententätigkeit.", "internship"},
		{"german praktiker is a practitioner, not a trainee", "Berater (m/w/d)", "Wir suchen einen erfahrenen Praktiker für unser Team.", ""},
		{"german praktische erfahrung is not an internship", "Analyst (m/w/d)", "Praktische Erfahrung im Controlling ist von Vorteil.", ""},
		{"german praktikant title", "Praktikant (m/w/d) im Vertrieb", "Wir freuen uns auf deine Bewerbung.", "internship"},
		{"german werkstudent title", "Werkstudent (m/w/d) Marketing", "Du studierst aktuell an einer Hochschule.", "internship"},
		{"german praktikum body offer", "Studentische Hilfskraft", "Wir bieten ein Praktikum für Studierende an.", "internship"},
		{"german werkstudent body role", "Marketing Assistenz", "Als Werkstudent unterstützt du unser Team im Tagesgeschäft.", "internship"},
		{"german internship title survives the intern adverb", "Praktikant (m/w/d)", "Bei uns kannst du intern aufzusteigen.", "internship"},
		{"english intern in body still counts", "Student Assistant", "Join us as an intern for the summer.", "internship"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := EmploymentType(c.title, c.desc); got != c.want {
				t.Errorf("EmploymentType(%q,%q) = %q, want %q", c.title, c.desc, got, c.want)
			}
		})
	}
}

func TestEmploymentBoilerplateKind(t *testing.T) {
	cases := []struct{ name, stored, title, desc, want string }{
		{"part-time pay policy", "part_time", "Manager", "Salaries for part-time roles will be pro-rated.", "part_time_pay_policy"},
		{"real part-time beside the policy", "part_time", "Analyst", "This is a part-time role. Salaries for part-time roles will be pro-rated.", ""},
		{"ats part-time with no phrase", "part_time", "Analyst", "Build the risk platform.", ""},
		{"full-time pay policy", "full_time", "Manager", "Salaries for full-time roles are not pro-rated.", "full_time_pay_policy"},
		{"permanent employees pay policy", "full_time", "Manager", "Pay for permanent employees is not pro-rated.", "full_time_pay_policy"},
		{"real full-time beside the policy", "full_time", "Engineer", "This is a full-time role. Salaries for full-time roles are not pro-rated.", ""},
		{"full-time title beside the policy", "full_time", "Full-time Analyst", "Salaries for full-time employees will not be pro-rated.", ""},
		{"permanent resident stored as full-time", "full_time", "Engineer", "Applicants must be a permanent resident or a citizen.", "permanent_status"},
		{"permanent position beside residency", "full_time", "Engineer", "Permanent position. Applicants must be a permanent resident.", ""},
		{"agreement contract stored as contract", "contract", "Counsel", "Signed under an agreement contract for service.", "contract_boilerplate"},
		{"contract for service stored as contract is the arrangement", "contract", "Dev", "Engaged on a contract for service.", ""},
		{"permanent status stored as full-time is the schedule", "full_time", "Engineer", "This role is permanent status.", ""},
		{"breach of contract stored as contract", "contract", "Counsel", "You will advise on breach of contract claims.", "contract_boilerplate"},
		{"temporary visa stored as contract", "contract", "Engineer", "We do not sponsor a temporary visa.", "contract_boilerplate"},
		{"real contract beside the legal phrase", "contract", "Dev", "12-month contract position. You will advise on breach of contract claims.", ""},
		{"german intern adverb stored as internship", "internship", "Business Analyst (m/w/d)", "Bei uns kannst du intern aufzusteigen.", "internship_german_boilerplate"},
		{"german experience phrase stored as internship", "internship", "Business Analyst (m/w/d)", "Erfahrungen durch Praktika oder Werkstudentenjobs sind von Vorteil.", "internship_german_boilerplate"},
		{"real german internship stored as internship", "internship", "Praktikant (m/w/d)", "Wir bieten ein Praktikum an.", ""},
		{"polish paid internship beside the german adverb is not boilerplate", "internship", "Business Analyst", "Bei uns kannst du intern aufzusteigen. Oferujemy płatny staż.", ""},
		{"ats internship with no phrase", "internship", "Analyst", "Build the risk platform.", ""},
		{"empty stored type", "", "Manager", "Salaries for part-time roles will be pro-rated.", ""},
		{"full-time stored over a part-time policy", "full_time", "Manager", "Salaries for part-time roles will be pro-rated.", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := EmploymentBoilerplateKind(c.stored, c.title, c.desc); got != c.want {
				t.Errorf("EmploymentBoilerplateKind(%q) = %q, want %q", c.stored, got, c.want)
			}
		})
	}
}

// TestEducationLevel pins what EducationLevel adds over edulevel.ForRequirement, whose own
// test holds the degree vocabulary: a real posting's markup goes through hardRequirementText
// first.
func TestEducationLevel(t *testing.T) {
	cases := []struct{ name, desc, want string }{
		{"unstated", "Strong coding skills required.", ""},
		{
			"alternatives in a posting's list",
			`<p>Profil</p><p><u>Who we are looking for</u></p><ul><li>You are currently pursuing or have completed a Bachelor’s or Master’s degree in Business, Economics, Hospitality, or a related field.</li></ul>`,
			"bachelor",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := EducationLevel(c.desc); got != c.want {
				t.Errorf("EducationLevel(%q) = %q, want %q", c.desc, got, c.want)
			}
		})
	}
}

func TestExperienceYearsMin(t *testing.T) {
	ptr := func(n int) *int { return &n }
	cases := []struct {
		name, desc string
		want       *int
	}{
		{"unstated", "Great communication skills.", nil},
		{"plain", "5 years of experience required.", ptr(5)},
		{"plus", "7+ years building distributed systems.", ptr(7)},
		{"range low end", "3-5 years of relevant experience.", ptr(3)},
		{"to range", "2 to 4 years experience.", ptr(2)},
		{"yrs abbrev", "10 yrs experience.", ptr(10)},
		{"min across mentions", "5 years of Go and 2 years of Kubernetes.", ptr(2)},
		{"age ignored", "Must be 18 years of age. 4+ years experience.", ptr(4)},
		{"hyperbole capped out", "100 years of fun awaits you.", nil},

		{"company with experience", "X is an international company with 20+ years of experience in developing modems.", nil},
		{"company having experience", "A family-owned software company having nearly 12 years in business.", nil},
		{"company history", "Our company has 15 years of experience in the market.", nil},
		{"employer experience", "We have over 20 years of experience building network equipment.", nil},
		{"employer duration", "We have been building network equipment for over 15 years.", nil},
		{"company duration", "The company has served customers for the past 10 years.", nil},
		{"employer introduction", "With 20+ years of experience, we help chipmakers solve hard problems.", nil},
		{"team introduction", "With over 12 years of industry experience, our team builds modems.", nil},

		{"requirement after history", "Our company has 15 years of experience in the market. You need 5+ years of Go experience.", ptr(5)},
		{"shorter company history", "Our team has 2 years of experience. You need 5-7 years of Go experience.", ptr(5)},
		{"opening for developer", "We have an opening for a developer with 5+ years of experience.", ptr(5)},
		{"looking for experience", "We are looking for 5+ years of experience in backend development.", ptr(5)},
		{"candidate expectation", "With 5+ years of experience, we expect you to own the service.", ptr(5)},
		{"candidate experience", "The ideal candidate has 5+ years of experience.", ptr(5)},
		{"candidate duration", "We need someone who has used Python for over 3 years.", ptr(3)},

		// An entry-level posting states the requirement in prose, not as a figure.
		// Reading only digits left that population indistinguishable from a posting
		// that says nothing at all, so the filter could not reach it.
		{"no experience required", "No prior experience required — we will train you.", ptr(0)},
		{"no experience necessary", "No experience necessary. Full training provided.", ptr(0)},
		{"no previous experience needed", "No previous experience needed for this role.", ptr(0)},
		{"copula between", "No prior experience is required for this position.", ptr(0)},
		{"zero wins the floor", "No prior experience required. 3 years with Go is a plus.", ptr(0)},
		{"hyperbole with explicit no-experience", "100 years of fun, no experience needed.", ptr(0)},

		// The phrase is about a TOOL, not the job: "no prior experience with X is
		// required" means X is optional. Requiring the statement to close without an
		// object in between is what keeps this out.
		{"tool-scoped is not entry level", "No prior experience with Kubernetes is required, but 5 years of backend is.", ptr(5)},
		{"domain-scoped is not entry level", "No previous experience in fintech required; 4+ years engineering expected.", ptr(4)},

		// The object can also TRAIL the requirement word, which reads the same way:
		// the tool is optional, the role is not. Guarding only the leading order
		// caught one word order and waved the other through.
		{"trailing tool scope", "No prior experience is required with our proprietary CRM. The role needs 5+ years of enterprise sales.", ptr(5)},
		{"trailing domain scope", "No experience required in Kubernetes, but 4 years of backend is expected.", ptr(4)},

		// A trailing "for <the role>" is the ordinary entry-level phrasing, not a
		// scoping object, so it must survive the guard above.
		{"trailing role reference still entry level", "No experience necessary for this position.", ptr(0)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := ExperienceYearsMin(c.desc)
			switch {
			case got == nil && c.want == nil:
			case got == nil || c.want == nil:
				t.Errorf("ExperienceYearsMin(%q) = %v, want %v", c.desc, got, c.want)
			case *got != *c.want:
				t.Errorf("ExperienceYearsMin(%q) = %d, want %d", c.desc, *got, *c.want)
			}
		})
	}
}

// TestValuesAreInVocabulary guards that every value the matchers can return is a
// member of the enrichment contract's controlled vocabulary, so jobfacts and the
// served enum never drift apart.
func TestValuesAreInVocabulary(t *testing.T) {
	for _, v := range []string{"internship", "part_time", "contract", "full_time", "fellowship"} {
		if !slices.Contains(vocab.EmploymentTypeValues, v) {
			t.Errorf("employment_type %q not in vocab.EmploymentTypeValues", v)
		}
	}
	for _, v := range []string{"none", "bachelor", "master", "phd"} {
		if !slices.Contains(vocab.EducationLevelValues, v) {
			t.Errorf("education_level %q not in vocab.EducationLevelValues", v)
		}
	}
	for _, v := range []string{"none", "a1", "a2", "b1", "b2", "c1", "native"} {
		if !slices.Contains(vocab.EnglishLevelValues, v) {
			t.Errorf("english_level %q not in vocab.EnglishLevelValues", v)
		}
	}
}

func TestEnglishLevel(t *testing.T) {
	cases := []struct{ name, desc, want string }{
		{"unstated", "Strong coding skills required.", ""},
		{"english mentioned, no level", "You will write docs in English.", ""},
		// CEFR codes, only in English context.
		{"cefr b2", "English level B2 required.", "b2"},
		{"cefr c1 code before english", "C1 English is a must.", "c1"},
		{"cefr russian context", "Английский язык на уровне B2.", "b2"},
		{"b2b is not b2", "We build B2B SaaS. English is used daily.", ""},
		{"a1 out of context ignored", "Experience with the Audi A1 platform.", ""},
		// Phrase levels (EN).
		{"native", "Native English speaker required.", "native"},
		{"fluent -> c1", "Fluent English is required.", "c1"},
		{"advanced -> c1", "Advanced English, written and spoken.", "c1"},
		{"upper-intermediate -> b2", "Upper-intermediate English or higher.", "b2"},
		{"intermediate -> b1", "Intermediate English is enough.", "b1"},
		{"pre-intermediate -> a2", "Pre-intermediate English acceptable.", "a2"},
		{"elementary -> a1", "Elementary English is fine.", "a1"},
		{"basic -> a2", "Basic English required.", "a2"},
		{"advanced degree is not english", "An advanced degree in CS is required.", ""},
		{"native app is not native english", "Build native iOS apps. English docs provided.", ""},
		// Phrase levels (RU).
		{"english conversational -> b1", "Conversational English is enough.", "b1"},
		{"russian native speaker -> native", "Требуется носитель английского языка.", "native"},
		{"russian fluent -> c1", "Свободный английский обязателен.", "c1"},
		{"russian conversational -> b1", "Нужен разговорный английский.", "b1"},
		{"russian above-average -> b2", "Английский выше среднего.", "b2"},
		{"russian average -> b1", "Английский на среднем уровне.", "b1"},
		{"russian basic -> a2", "Базовый английский достаточно.", "a2"},
		// Phrase levels (PL) — Polish boards (NoFluffJobs, JustJoinIT) state English
		// requirements in Polish; "angielski" is Polish for "English".
		{"polish cefr b2", "Angielski na poziomie min. B2+ -> międzynarodowa współpraca", "b2"},
		{"polish fluent -> c1", "Biegły angielski jest wymagany.", "c1"},
		{"polish advanced -> c1", "Zaawansowana znajomość języka angielskiego.", "c1"},
		{"polish upper-intermediate -> b2", "Wyższy średniozaawansowany angielski.", "b2"},
		{"polish intermediate -> b1", "Średniozaawansowany angielski wystarczy.", "b1"},
		{"polish conversational -> b1", "Komunikatywny angielski.", "b1"},
		{"polish beginner -> a1", "Początkujący angielski jest ok.", "a1"},
		{"polish basic -> a2", "Podstawowa znajomość angielskiego.", "a2"},
		{"polish no english -> none", "Bez angielskiego.", "none"},
		// Minimum-of-several and explicit none.
		{"range takes the floor", "English from intermediate to advanced.", "b1"},
		{"explicit no english -> none", "No English required for this role.", "none"},
		{"positive beats no-english phrase", "B2 English; no advanced English needed.", "b2"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := EnglishLevel(c.desc); got != c.want {
				t.Errorf("EnglishLevel(%q) = %q, want %q", c.desc, got, c.want)
			}
		})
	}
}

// EnglishLevel's near/spanNear matching is O(#keyword-matches × #phrase-matches) in the
// worst case, so a description with no upper bound could turn one job's derivation into
// a CPU-bound stall on the per-job ingest path (a scraped/SEO-padded posting repeating
// "english"/CEFR-like tokens without ever pairing them closely). A real signal placed
// past englishScanMaxRunes must be invisible to EnglishLevel — proof the input is
// actually bounded, not just that the matching is fast on realistic descriptions.
func TestEnglishLevelIgnoresContentPastTheLengthCap(t *testing.T) {
	padding := strings.Repeat("x ", englishScanMaxRunes) // far past the cap on its own
	beyondCap := padding + "Advanced English is required."
	if got := EnglishLevel(beyondCap); got != "" {
		t.Errorf("EnglishLevel returned %q for a signal placed past the length cap, want \"\" (the cap must apply before matching)", got)
	}

	// The same signal, comfortably inside the cap, is still found — the cap must not
	// suppress an ordinary, in-range description.
	withinCap := "Advanced English is required." + strings.Repeat("x", 100)
	if got := EnglishLevel(withinCap); got != "c1" {
		t.Errorf("EnglishLevel(%q) = %q, want %q", withinCap, got, "c1")
	}
}
