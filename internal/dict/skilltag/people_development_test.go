package skilltag

import (
	"slices"
	"testing"
)

// The people-development craft, in English and Danish.
func TestParse_PeopleDevelopmentCraft(t *testing.T) {
	cases := []struct{ text, want string }{
		{"You bring 5+ years of change management experience.", "change-management"},
		{"Strong change leadership and stakeholder skills.", "change-management"},
		{"Du har erfaring med forandringsledelse i en kompleks organisation.", "change-management"},
		{"Som forandringsleder driver du implementeringen.", "change-management"},
		{"Prosci certification is a plus.", "prosci"},
		{"Familiar with the ADKAR model.", "prosci"},
		{"An experienced facilitator of senior leadership offsites.", "facilitation"},
		{"Excellent workshop facilitation skills.", "facilitation"},
		{"Du er stærk i facilitering af workshops.", "facilitation"},
		{"Vi søger en erfaren proceskonsulent.", "facilitation"},
		{"Background in learning design for blended programmes.", "learning-design"},
		{"Supervised a team of learning designers creating onboarding courses.", "learning-design"},
		{"Erfaring med læringsdesign og digitale læringsforløb.", "learning-design"},
		{"Instructional design experience (ADDIE, SAM).", "instructional-design"},
		{"Work with our instructional designers on e-learning.", "instructional-design"},
		{"Apply the ADDIE model to new courses.", "instructional-design"},
		{"Run a training needs assessment before designing the curriculum.", "training-needs-analysis"},
		{"Use the Kirkpatrick model for training evaluation.", "training-evaluation"},
		{"Use machine learning evaluation pipelines and own employee learning evaluation.", "training-evaluation"},
		{"Experience with curriculum development.", "curriculum-design"},
		{"Apply adult learning principles.", "adult-learning"},
		{"Author courses in Articulate Storyline.", "articulate-storyline"},
		{"Create modules in Rise 360.", "rise-360"},
		{"Publish SCORM packages.", "scorm"},
		{"Support learning records over xAPI.", "xapi"},
		{"Send course events through the Learning Experience API.", "xapi"},
		{"Own LMS administration.", "lms-administration"},
		{"Set the learning strategy for the organization.", "learning-strategy"},
		{"Report learner outcomes with learning analytics.", "learning-analytics"},
		{"Build machine learning analytics and report employee learning analytics.", "learning-analytics"},
		{"Build AI learning analytics pipelines for ranking models and report employee learning analytics.", "learning-analytics"},
		{"Own active learning strategies for employee training.", "learning-strategy"},
		{"Select employee training evaluation measures alongside machine learning training evaluation.", "training-evaluation"},
		{"Use supervised learning strategies and set the employee learning strategy.", "learning-strategy"},
		{"Develop competency frameworks for managers.", "competency-frameworks"},
		{"You will own leadership development for 400 managers.", "leadership-development"},
		{"Du får ansvar for lederudvikling og talentprogrammer.", "leadership-development"},
		{"Design og afvikling af lederudviklingsforløb.", "leadership-development"},
		{"A background in organizational development or HR.", "organisational-development"},
		{"Lead organisational effectiveness reviews.", "organisational-development"},
		{"Erfaring med organisationsudvikling er et krav.", "organisational-development"},
		{"Vi søger en OD-konsulent til vores HR-team.", "organisational-development"},
		{"Set and track team OKRs every quarter.", "okrs"},
		{"Experience with objectives and key results.", "okrs"},
		{"Run service design sprints with frontline staff.", "service-design"},
		{"Lead systems and service design for citizen services.", "service-design"},
		{"Experience with change management tools such as Prosci and ADKAR.", "change-management"},
		{"Du har baggrund i servicedesign.", "service-design"},
		{"Training in applied improvisation is welcome.", "applied-improv"},
		{"Lead stakeholder engagement across the region.", "stakeholder-management"},
		{"Du er god til interessenthåndtering.", "stakeholder-management"},
		{"We are hiring an AI Change Manager.", "ai-enablement"},
		{"Lead AI change management for the operations teams.", "ai-enablement"},
		{"Drive AI adoption across the company.", "ai-enablement"},
		{"Own AI enablement for every business unit.", "ai-enablement"},
	}
	for _, tc := range cases {
		if got := Parse(tc.text); !slices.Contains(got, tc.want) {
			t.Errorf("Parse(%q) = %v, want it to contain %q", tc.text, got, tc.want)
		}
	}
}

// Engineering and other postings that spell an alias and mean another thing.
func TestParse_PeopleDevelopmentHomonyms(t *testing.T) {
	cases := []struct{ text, unwanted string }{
		{"Follow ITIL incident, problem and change management processes.", "change-management"},
		{"Experience with incident and change management in ServiceNow.", "change-management"},
		{"Own change and release management for the platform.", "change-management"},
		{"Run IT change management and the CAB.", "change-management"},
		{"Database change management with Liquibase.", "change-management"},
		{"Log every deployment in the change management system.", "change-management"},
		{"Maintain our change management tooling in ServiceNow.", "change-management"},
		{"Engineering change management in Teamcenter.", "change-management"},
		{"Strong REST API and service design skills.", "service-design"},
		{"Microservice design and service design patterns.", "service-design"},
		{"Design backend APIs using microservice service design.", "service-design"},
		{"Machine learning design reviews for ranking models.", "learning-design"},
		{"Machine learning designers build ranking models.", "learning-design"},
		{"Supervised learning designers work on classifiers.", "learning-design"},
		{"Own our machine learning strategy for ranking models.", "learning-strategy"},
		{"Develop machine learning evaluation pipelines for ranking models.", "training-evaluation"},
		{"Build machine learning analytics pipelines for ranking models.", "learning-analytics"},
		{"Build AI learning analytics pipelines for ranking models.", "learning-analytics"},
		{"Build machine learning training evaluation pipelines for ranking models.", "training-evaluation"},
		{"Develop active learning strategies to select unlabeled data for models.", "learning-strategy"},
		{"Develop supervised learning strategies for ranking models.", "learning-strategy"},
		{"Run unsupervised learning evaluation on clustering models.", "training-evaluation"},
		{"Required experience\nAPI development with REST.", "xapi"},
		{"Integrate with our payment facilitator partners.", "facilitation"},
		{"We comply with anti-bribery law and forbid facilitation payments.", "facilitation"},
		{"Trade facilitation and customs clearance.", "facilitation"},
		{"We offer leadership development opportunities.", "leadership-development"},
		{"Experience with Kafka and data pipelines in okr. Praha-východ.", "okrs"},
		{"Please ask for Addie at the front desk.", "instructional-design"},
		{"Change request handling via Jira.", "change-management"},
	}
	for _, tc := range cases {
		if got := Parse(tc.text); slices.Contains(got, tc.unwanted) {
			t.Errorf("Parse(%q) = %v, must not contain %q", tc.text, got, tc.unwanted)
		}
	}
}

// A method names the posting's subject, never a technology, so it must not lift the gate
// off an ambiguous word: "AI" here is prose, not a requirement.
func TestParse_PeopleDevelopmentDoesNotCorroborate(t *testing.T) {
	got := Parse("Lead change management and workshop facilitation as we bring in AI.")
	if slices.Contains(got, "ai") {
		t.Errorf("Parse = %v, the change vocabulary must not corroborate ai", got)
	}
	if got := Parse("Lead stakeholder engagement as we bring in AI."); slices.Contains(got, "ai") || !slices.Contains(got, "stakeholder-management") {
		t.Errorf("Parse = %v, want stakeholder-management without ai", got)
	}
	for _, c := range []string{"change-management", "facilitation"} {
		if !slices.Contains(got, c) {
			t.Errorf("Parse = %v, want %q", got, c)
		}
	}
}

// The same craft in German, Dutch, French, Spanish, Portuguese and Polish.
func TestParse_PeopleDevelopmentByLanguage(t *testing.T) {
	cases := []struct{ text, want string }{
		// German.
		{"Erfahrung im Veränderungsmanagement ist ein Muss.", "change-management"},
		{"Sie begleiten die Organisationsentwicklung des Konzerns.", "organisational-development"},
		{"Konzeption der Führungskräfteentwicklung.", "leadership-development"},
		{"Sicher in Workshopmoderation und Moderationstechniken.", "facilitation"},
		// Dutch.
		{"Ervaring met verandermanagement en veranderkunde.", "change-management"},
		{"Je werkt aan organisatieontwikkeling.", "organisational-development"},
		{"Je ontwerpt programma's voor leiderschapsontwikkeling.", "leadership-development"},
		{"Ervaring met procesbegeleiding van teams.", "facilitation"},
		// French.
		{"Expérience en conduite du changement exigée.", "change-management"},
		{"Vous pilotez l'accompagnement au changement.", "change-management"},
		{"Expert en développement organisationnel.", "organisational-development"},
		{"Maîtrise de l'ingénierie pédagogique.", "instructional-design"},
		{"Vous êtes facilitatrice de séminaires.", "facilitation"},
		// Spanish.
		{"Experiencia en gestión del cambio.", "change-management"},
		{"Formación en desarrollo organizacional.", "organisational-development"},
		{"Planes de desarrollo de liderazgo.", "leadership-development"},
		{"Experiencia en diseño instruccional.", "instructional-design"},
		{"Buscamos un facilitador de talleres.", "facilitation"},
		{"Experiencia en diseño de servicios públicos.", "service-design"},
		{"Diseño de servicios aplicados a la atención ciudadana.", "service-design"},
		{"Design de serviços aplicados à restauração.", "service-design"},
		// Portuguese.
		{"Experiência em gestão da mudança.", "change-management"},
		{"Atuação em desenvolvimento organizacional.", "organisational-development"},
		{"Trilhas de desenvolvimento de lideranças.", "leadership-development"},
		{"Conhecimento de design instrucional.", "instructional-design"},
		{"Experiência com design de serviços.", "service-design"},
		// Polish.
		{"Doświadczenie w zarządzaniu zmianą.", "change-management"},
		{"Wspieranie rozwoju organizacyjnego firmy.", "organisational-development"},
		{"Programy rozwoju przywództwa.", "leadership-development"},
		{"Prowadzenie warsztatów i facylitacja spotkań.", "facilitation"},
		{"Znajomość metod projektowania usług.", "service-design"},
	}
	for _, tc := range cases {
		if got := Parse(tc.text); !slices.Contains(got, tc.want) {
			t.Errorf("Parse(%q) = %v, want it to contain %q", tc.text, got, tc.want)
		}
	}
}

// The other languages' homonyms: ITIL's plural change desk, the engineering change, the
// payment facilitator, the "help the company grow" boilerplate.
func TestParse_PeopleDevelopmentHomonymsByLanguage(t *testing.T) {
	cases := []struct{ text, unwanted string }{
		{"Pflege des Änderungsmanagements in der Konstruktion.", "change-management"},
		{"Processus ITIL : gestion des incidents et gestion des changements.", "change-management"},
		{"Gestión de incidencias y gestión de cambios (ITIL).", "change-management"},
		{"Processos ITIL de gestão de mudanças.", "change-management"},
		{"Znajomość ITIL: zarządzanie zmianami i incydentami.", "change-management"},
		{"Przyczynisz się do rozwoju organizacji.", "organisational-development"},
		{"Integración con un facilitador de pagos.", "facilitation"},
		{"Integração com facilitadores de pagamentos.", "facilitation"},
		{"Intégration avec un facilitateur de paiement.", "facilitation"},
		{"Experiência com design de serviços REST e APIs em microsserviços.", "service-design"},
		{"Experiencia en diseño de servicios web.", "service-design"},
		{"Experiencia en diseño de servicios de software y APIs.", "service-design"},
		{"Plan de gestion du changement climatique.", "change-management"},
		{"Gestión del cambio climático en la región.", "change-management"},
		{"Gestão da mudança climática.", "change-management"},
		{"Lead climate change management programmes.", "change-management"},
	}
	for _, tc := range cases {
		if got := Parse(tc.text); slices.Contains(got, tc.unwanted) {
			t.Errorf("Parse(%q) = %v, must not contain %q", tc.text, got, tc.unwanted)
		}
	}
}
