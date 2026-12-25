package skilltag

import "github.com/strelov1/freehire/internal/platform/regexp"

// peopleDevelopmentPhraseAliases is the craft of changing how an organisation works: change
// management, facilitation, learning and instructional design, leadership and organisational
// development, OKRs, service design, applied improvisation. English, Danish, German, Dutch,
// French, Spanish, Portuguese and Polish, because a posting in those languages writes its
// own established term ("forandringsledelse", "Veränderungsmanagement", "conduite du
// changement", "zarządzanie zmianą") where an English one writes the phrase. Accented and
// unaccented spellings are both listed: the phrase pass does not fold accents.
//
// Every canonical here is derived into nonCorroboratingPhrases: a method names the posting's
// subject, never a technology, so none may lift the gate off a neighbouring ambiguous word.
//
// "proceskonsulent" is facilitation, which is what a Danish process consultant sells.
//
// Each alias that an engineering posting also writes with another meaning is masked before
// that canonical is read (phraseGates): the ITIL change desk, the API's service design,
// machine-learning design, the payment facilitator. What is deliberately absent:
//   - bare "facilitation": "facilitation payments" is anti-bribery boilerplate and "trade
//     facilitation" a customs duty; only the practice's own phrases resolve.
//   - the verb "facilitate", in either language: every posting facilitates something.
//   - "learning and development": a benefits line as often as a skill.
//   - "change manager": it is also the ITIL change desk's role.
//   - the plural change desks: French "gestion des changements", Spanish "gestión de
//     cambios", Portuguese "gestão de mudanças", Polish "zarządzanie zmianami" are ITIL's;
//     only the singular organisational forms are aliases. German "Änderungsmanagement" is
//     the design office's engineering change.
//   - Polish "rozwój organizacji": "przyczynić się do rozwoju organizacji" is boilerplate
//     for "help the company grow"; only "rozwój organizacyjny" is the discipline.
var peopleDevelopmentPhraseAliases = []phraseAlias{
	{"change management", "change-management"},
	{"change leadership", "change-management"},
	{"forandringsledelse", "change-management"}, {"forandringsledelsen", "change-management"},
	{"forandringsleder", "change-management"}, {"forandringsledere", "change-management"},
	// ADKAR is Prosci's model: naming either names the same method.
	{"prosci", "prosci"}, {"adkar", "prosci"}, {"prosci adkar", "prosci"},
	{"facilitator", "facilitation"}, {"facilitators", "facilitation"},
	{"facilitation skills", "facilitation"},
	{"workshop facilitation", "facilitation"}, {"meeting facilitation", "facilitation"},
	{"group facilitation", "facilitation"}, {"process facilitation", "facilitation"},
	{"graphic facilitation", "facilitation"},
	{"facilitering", "facilitation"}, {"faciliteringen", "facilitation"},
	{"procesfacilitering", "facilitation"}, {"procesfacilitator", "facilitation"},
	{"proceskonsulent", "facilitation"}, {"proceskonsulenter", "facilitation"},
	{"learning design", "learning-design"},
	{"learning designer", "learning-design"}, {"learning designers", "learning-design"},
	{"learning experience design", "learning-design"},
	{"læringsdesign", "learning-design"}, {"læringsdesigner", "learning-design"},
	{"instructional design", "instructional-design"},
	{"instructional designer", "instructional-design"}, {"instructional designers", "instructional-design"},
	{"instructional systems design", "instructional-design"},
	{"training needs analysis", "training-needs-analysis"},
	{"training needs assessment", "training-needs-analysis"},
	{"learning needs analysis", "training-needs-analysis"},
	{"learning needs assessment", "training-needs-analysis"},
	{"training evaluation", "training-evaluation"},
	{"learning evaluation", "training-evaluation"},
	{"kirkpatrick model", "training-evaluation"},
	{"curriculum design", "curriculum-design"},
	{"curriculum development", "curriculum-design"},
	{"adult learning", "adult-learning"},
	{"andragogy", "adult-learning"},
	{"articulate storyline", "articulate-storyline"},
	{"storyline 360", "articulate-storyline"},
	{"rise 360", "rise-360"},
	{"articulate rise", "rise-360"},
	{"sharable content object reference model", "scorm"},
	{"learning experience api", "xapi"},
	{"lms administration", "lms-administration"},
	{"lms administrator", "lms-administration"},
	{"learning management system administration", "lms-administration"},
	{"learning management systems administration", "lms-administration"},
	{"learning strategy", "learning-strategy"},
	{"learning strategies", "learning-strategy"},
	{"learning analytics", "learning-analytics"},
	{"competency framework", "competency-frameworks"},
	{"competency frameworks", "competency-frameworks"},
	{"leadership development", "leadership-development"},
	{"lederudvikling", "leadership-development"}, {"lederudviklingen", "leadership-development"},
	{"lederudviklingsforløb", "leadership-development"},
	{"lederudviklingsprogram", "leadership-development"},
	{"organisational development", "organisational-development"},
	{"organizational development", "organisational-development"},
	{"organisation development", "organisational-development"},
	{"organization development", "organisational-development"},
	{"organisational effectiveness", "organisational-development"},
	{"organizational effectiveness", "organisational-development"},
	{"organisationsudvikling", "organisational-development"},
	{"organisationsudviklingen", "organisational-development"},
	{"od konsulent", "organisational-development"}, {"od konsulenter", "organisational-development"},
	{"od consultant", "organisational-development"},
	{"objectives and key results", "okrs"}, {"objectives & key results", "okrs"},
	{"service design", "service-design"},
	{"service designer", "service-design"}, {"service designers", "service-design"},
	{"service blueprinting", "service-design"},
	{"servicedesign", "service-design"}, {"servicedesigner", "service-design"},
	{"applied improv", "applied-improv"}, {"applied improvisation", "applied-improv"},

	// German.
	{"veränderungsmanagement", "change-management"}, {"changemanagement", "change-management"},
	{"organisationsentwicklung", "organisational-development"},
	{"führungskräfteentwicklung", "leadership-development"},
	{"workshopmoderation", "facilitation"}, {"moderation von workshops", "facilitation"},
	{"moderationstechniken", "facilitation"},
	// Dutch. "Procesbegeleider" is the facilitator (dutch.go vetoes it as a care worker).
	{"verandermanagement", "change-management"}, {"veranderkunde", "change-management"},
	{"organisatieontwikkeling", "organisational-development"},
	{"leiderschapsontwikkeling", "leadership-development"},
	{"procesbegeleiding", "facilitation"}, {"procesbegeleider", "facilitation"},
	// French.
	{"conduite du changement", "change-management"},
	{"accompagnement du changement", "change-management"}, {"accompagnement au changement", "change-management"},
	{"gestion du changement", "change-management"},
	{"développement organisationnel", "organisational-development"},
	{"developpement organisationnel", "organisational-development"},
	{"développement du leadership", "leadership-development"},
	{"developpement du leadership", "leadership-development"},
	{"ingénierie pédagogique", "instructional-design"}, {"ingenierie pedagogique", "instructional-design"},
	{"facilitateur", "facilitation"}, {"facilitatrice", "facilitation"},
	{"animation d'ateliers", "facilitation"},
	// Spanish.
	{"gestión del cambio", "change-management"}, {"gestion del cambio", "change-management"},
	{"desarrollo organizacional", "organisational-development"},
	{"desarrollo de liderazgo", "leadership-development"},
	{"diseño instruccional", "instructional-design"}, {"diseno instruccional", "instructional-design"},
	{"diseño de servicios", "service-design"},
	// Spanish and Portuguese share the facilitator.
	{"facilitador", "facilitation"}, {"facilitadora", "facilitation"}, {"facilitadores", "facilitation"},
	// Portuguese.
	{"gestão da mudança", "change-management"}, {"gestao da mudanca", "change-management"},
	{"gestão de mudança organizacional", "change-management"},
	{"desenvolvimento organizacional", "organisational-development"},
	{"desenvolvimento de liderança", "leadership-development"},
	{"desenvolvimento de lideranças", "leadership-development"},
	{"design instrucional", "instructional-design"},
	{"design de serviços", "service-design"},
	// Polish.
	{"zarządzanie zmianą", "change-management"}, {"zarządzania zmianą", "change-management"},
	{"zarządzaniu zmianą", "change-management"}, {"zarządzaniem zmianą", "change-management"},
	{"rozwój organizacyjny", "organisational-development"},
	{"rozwoju organizacyjnego", "organisational-development"},
	{"rozwój przywództwa", "leadership-development"}, {"rozwoju przywództwa", "leadership-development"},
	{"facylitacja", "facilitation"}, {"facylitacji", "facilitation"},
	{"facylitator", "facilitation"}, {"facylitatorka", "facilitation"},
	{"projektowanie usług", "service-design"}, {"projektowania usług", "service-design"},
}

// itilChangeManagementRE is change management on the IT service desk (ITIL): a change request
// through a change advisory board, written beside its sibling ITIL processes or named by the
// estate it changes. It is a different job from leading people through a change.
var itilChangeManagementRE = regexp.MustCompile(
	`\b(?:incident|problem|release|configuration|request|asset)(?:[-_\s]+management)?` +
		`(?:\s*(?:,|/|&|\band\b|\bog\b|\bor\b)\s*(?:and\s+|og\s+)?(?:incident|problem|release|configuration|request|asset)(?:[-_\s]+management)?)*` +
		`\s*(?:,|/|&|\band\b|\bog\b|\bor\b)\s*(?:and\s+|og\s+)?change[-_\s]+management\b` +
		`|\bchange[-_\s]*(?:,|/|&|\band\b|\bog\b)[-_\s]*(?:release|incident|problem|configuration)[-_\s]+management\b` +
		`|\b(?:itil|it|servicenow|database|schema|engineering)[-_\s]+change[-_\s]+management\b` +
		`|\bchange[-_\s]+management\s*\(\s*itil` +
		`|\bchange[-_\s]+management[-_\s]+(?:tickets?|requests?|records?|systems?|tooling|board|cab)\b` +
		// Climate change is the sustainability seat's, in every language.
		`|\bclimate[-_\s]+change\b|\b(?:changement|cambio|mudan(?:ç|c)a)[-_\s]+clim\p{L}*`)

// engineeringServiceDesignRE is the design of a software service: an API, a microservice, a
// backend. ITIL's own "Service Design" stage is masked with it.
var engineeringServiceDesignRE = regexp.MustCompile(
	`\b(?:api|apis|web|rest|restful|grpc|backend|back[-_\s]end|microservices?|cloud|distributed|software|platform|itil)` +
		`(?:[-_\s]*(?:/|&|\band\b)[-_\s]*|[-_\s]+)service[-_\s]+design\b` +
		`|\bservice[-_\s]+design[-_\s]+(?:patterns?|package)\b` +
		// The Spanish and Portuguese spelling, followed by the software it designs.
		// Each qualifier ends at a word edge: "aplicaciones" and "restauración" are no API.
		`|\b(?:design|dise(?:ñ|n)o)[-_\s]+de[-_\s]+servi\p{L}*[-_\s]+(?:(?:e|y|and|de|para)[-_\s]+)?` +
		`(?:(?:rest|restful|grpc|web|backend|soap|apis?|software)(?:[^\p{L}\p{N}]|$)|micross?ervi\p{L}*)`)

var machineLearningMethodRE = regexp.MustCompile(
	`\b(?:(?:machine|deep|reinforcement|federated|statistical|supervised|unsupervised|transfer)[-_\s]+learning[-_\s]+` +
		`(?:design(?:ers?)?|strateg(?:y|ies)|(?:training[-_\s]+)?evaluation|analytics)` +
		`|ai[-_\s]+learning[-_\s]+analytics[-_\s]+(?:pipelines?[-_\s]+)?(?:for|on)[-_\s]+` +
		`(?:(?:ranking|machine[-_\s]+learning)[-_\s]+)?models?` +
		`|active[-_\s]+learning[-_\s]+strateg(?:y|ies)[-_\s]+(?:for|to[-_\s]+(?:select|label|sample))` +
		`[-_\s]+unlabell?ed[-_\s]+data)\b`)

// paymentFacilitatorRE is the payment facilitator (PayFac) of card acquiring.
var paymentFacilitatorRE = regexp.MustCompile(`\bpayments?[-_\s]+facilitators?\b|\bfacilitador(?:a|es)?\s+de\s+pag(?:os?|amentos?)\b|\bfacilitat(?:eur|rice)s?\s+de\s+paiements?\b`)

// leadershipDevelopmentPerkRE is the benefits line, not the craft.
var leadershipDevelopmentPerkRE = regexp.MustCompile(`\bleadership[-_\s]+development[-_\s]+opportunit(?:y|ies)\b`)
