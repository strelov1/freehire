package skilltag

import "github.com/strelov1/freehire/internal/platform/regexp"

// peopleDevelopmentPhraseAliases is the craft of changing how an organisation works: change
// management, facilitation, learning and instructional design, leadership and organisational
// development, OKRs, service design, applied improvisation. English and Danish, because a
// Danish posting writes the Danish compound ("forandringsledelse", "lederudvikling") where
// an English one writes the phrase.
//
// Every canonical here is derived into nonCorroboratingPhrases: a method names the posting's
// subject, never a technology, so none may lift the gate off a neighbouring ambiguous word.
//
// "proceskonsulent" is facilitation, which is what a Danish process consultant sells.
//
// Each alias that an engineering posting also writes with another meaning is masked before
// that canonical is read (phraseHomonyms): the ITIL change desk, the API's service design,
// machine-learning design, the payment facilitator. What is deliberately absent:
//   - bare "facilitation": "facilitation payments" is anti-bribery boilerplate and "trade
//     facilitation" a customs duty; only the practice's own phrases resolve.
//   - the verb "facilitate", in either language: every posting facilitates something.
//   - "learning and development": a benefits line as often as a skill.
//   - "change manager": it is also the ITIL change desk's role.
var peopleDevelopmentPhraseAliases = []phraseAlias{
	{"change management", "change-management"},
	{"change leadership", "change-management"},
	{"forandringsledelse", "change-management"}, {"forandringsledelsen", "change-management"},
	{"forandringsleder", "change-management"}, {"forandringsledere", "change-management"},
	// ADKAR is Prosci's model: naming either names the same method.
	{"prosci", "prosci"}, {"adkar", "prosci"},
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
		`|\bchange[-_\s]+management[-_\s]+(?:tickets?|requests?|records?|tool(?:s|ing)?|systems?|board|cab)\b`)

// engineeringServiceDesignRE is the design of a software service: an API, a microservice, a
// backend. ITIL's own "Service Design" stage is masked with it.
var engineeringServiceDesignRE = regexp.MustCompile(
	`\b(?:api|apis|web|rest|restful|grpc|backend|back[-_\s]end|cloud|distributed|system|systems|software|platform|itil)` +
		`(?:[-_\s]*(?:/|&|\band\b)[-_\s]*|[-_\s]+)service[-_\s]+design\b` +
		`|\bservice[-_\s]+design[-_\s]+(?:patterns?|package)\b`)

// machineLearningDesignRE is the design of a model or a training system.
var machineLearningDesignRE = regexp.MustCompile(`\b(?:machine|deep|reinforcement|federated|statistical)[-_\s]+learning[-_\s]+design`)

// paymentFacilitatorRE is the payment facilitator (PayFac) of card acquiring.
var paymentFacilitatorRE = regexp.MustCompile(`\bpayments?[-_\s]+facilitators?\b`)

// leadershipDevelopmentPerkRE is the benefits line, not the craft.
var leadershipDevelopmentPerkRE = regexp.MustCompile(`\bleadership[-_\s]+development[-_\s]+opportunit(?:y|ies)\b`)
