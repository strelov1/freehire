package skilltag

import (
	"strings"

	"github.com/strelov1/freehire/internal/platform/regexp"
)

// financePhraseAliases is the craft of banks, payment companies, investors and insurers, and the
// finance words an executive's CV carries ("P&L", "M&A", "FP&A"). Each spelling was counted in
// 2,600 live banking, payments, investment and insurance postings and in 5,600 random English ones
// (2026-12-26).
//
// Kinds of one thing share a canonical (market, liquidity and operational risk are risk management,
// a chargeback belongs to card payments): each canonical takes a vector position for good
// (internal/dict/skillvec), and a named product or standard seen in a handful of postings takes none.
//
// Every canonical here is derived into nonCorroboratingPhrases: naming the trade is no evidence of
// a technology, so none may lift the gate off a neighbouring ambiguous word (`ai`, `crm`, `react`).
//
// What is deliberately absent:
//   - bare "payments", "payment processing" and "treasury": bonus payments, a waiter who takes
//     payment, and a ministry.
//   - "asset management": IT assets, plant maintenance and media files are managed under that name.
//   - "private equity", "venture capital", "hedge fund", "securities" and "brokerage": they say who
//     the employer is.
//   - "relationship management": it is the middle of "customer relationship management".
var financePhraseAliases = []phraseAlias{
	// Banking.
	{"retail banking", "retail-banking"},
	{"consumer banking", "retail-banking"},
	{"branch banking", "retail-banking"},
	{"corporate banking", "corporate-banking"},
	{"commercial banking", "corporate-banking"},
	{"business banking", "corporate-banking"},
	{"wholesale banking", "corporate-banking"},
	{"transaction banking", "corporate-banking"},
	{"private banking", "private-banking"},
	{"investment banking", "investment-banking"},
	{"digital banking", "digital-banking"},
	{"online banking", "digital-banking"},
	{"mobile banking", "digital-banking"},
	{"internet banking", "digital-banking"},
	{"open banking", "open-banking"},
	{"core banking", "core-banking"},
	{"islamic banking", "islamic-finance"},
	{"islamic finance", "islamic-finance"},
	{"sharia compliant", "islamic-finance"}, {"shariah compliant", "islamic-finance"},
	{"sharia compliance", "islamic-finance"}, {"shariah compliance", "islamic-finance"},
	{"sukuk", "islamic-finance"},
	{"trade finance", "trade-finance"},
	{"letter of credit", "trade-finance"}, {"letters of credit", "trade-finance"},
	{"documentary credit", "trade-finance"}, {"documentary credits", "trade-finance"},
	{"treasury management", "treasury-management"},
	{"treasury operations", "treasury-management"},
	{"corporate treasury", "treasury-management"},

	// Payments.
	{"payment system", "payment-systems"}, {"payment systems", "payment-systems"},
	{"payments system", "payment-systems"}, {"payments systems", "payment-systems"},
	{"payment gateway", "payment-systems"}, {"payment gateways", "payment-systems"},
	{"payment platform", "payment-systems"}, {"payment platforms", "payment-systems"},
	{"payments platform", "payment-systems"}, {"payments platforms", "payment-systems"},
	{"payment infrastructure", "payment-systems"}, {"payments infrastructure", "payment-systems"},
	{"payment rails", "payment-systems"},
	{"payments ecosystem", "payment-systems"},
	{"payments industry", "payment-systems"},
	{"digital payments", "payment-systems"},
	{"instant payments", "payment-systems"},
	{"real-time payments", "payment-systems"},
	{"cross-border payments", "payment-systems"},
	{"international payments", "payment-systems"},
	{"correspondent banking", "payment-systems"},
	{"sepa payments", "payment-systems"}, {"sepa credit transfer", "payment-systems"},
	{"sepa direct debit", "payment-systems"},
	{"digital wallet", "payment-systems"}, {"digital wallets", "payment-systems"},
	{"mobile wallet", "payment-systems"}, {"mobile wallets", "payment-systems"},
	{"e-wallet", "payment-systems"}, {"e-wallets", "payment-systems"},
	{"ewallet", "payment-systems"}, {"ewallets", "payment-systems"},
	// The bare "SWIFT" needs its capitals and a payments context: see casedContextPhrases.
	{"swift payment", "payment-systems"}, {"swift payments", "payment-systems"},
	{"swift message", "payment-systems"}, {"swift messages", "payment-systems"},
	{"swift messaging", "payment-systems"},
	{"swift transfers", "payment-systems"},
	{"swift network", "payment-systems"},
	{"iso 20022", "iso-20022"}, {"iso20022", "iso-20022"},
	{"card payments", "card-payments"},
	{"card scheme", "card-payments"}, {"card schemes", "card-payments"},
	{"card issuing", "card-payments"},
	{"card issuance", "card-payments"},
	{"card acquiring", "card-payments"},
	{"merchant acquiring", "card-payments"},
	{"merchant services", "card-payments"},
	{"chargeback", "card-payments"}, {"chargebacks", "card-payments"},

	// Lending and risk.
	{"loan origination", "lending"}, {"loan originations", "lending"},
	{"loan processing", "lending"},
	{"loan servicing", "lending"},
	{"lending products", "lending"},
	{"commercial lending", "lending"},
	{"corporate lending", "lending"},
	{"business lending", "lending"},
	{"sme lending", "lending"},
	{"consumer lending", "lending"},
	{"retail lending", "lending"},
	{"mortgage lending", "mortgage-lending"},
	{"mortgage origination", "mortgage-lending"},
	{"mortgage servicing", "mortgage-lending"},
	{"home lending", "mortgage-lending"},
	{"residential lending", "mortgage-lending"},
	{"underwriting", "underwriting"},
	{"credit risk", "credit-risk"},
	{"credit analysis", "credit-risk"},
	{"credit appraisal", "credit-risk"},
	{"credit assessment", "credit-risk"}, {"credit assessments", "credit-risk"},
	{"credit scoring", "credit-risk"},
	{"credit scorecard", "credit-risk"}, {"credit scorecards", "credit-risk"},
	{"risk management", "risk-management"},
	{"enterprise risk", "risk-management"},
	{"market risk", "risk-management"},
	{"liquidity risk", "risk-management"},
	{"operational risk", "risk-management"},
	{"asset liability management", "risk-management"},

	// Financial crime, regulation and accounting rules.
	{"fraud prevention", "fraud-prevention"},
	{"fraud detection", "fraud-prevention"},
	{"fraud investigation", "fraud-prevention"}, {"fraud investigations", "fraud-prevention"},
	{"fraud risk", "fraud-prevention"},
	{"anti-fraud", "fraud-prevention"},
	{"financial crime", "aml"}, {"financial crimes", "aml"},
	{"transaction monitoring", "aml"},
	{"sanctions screening", "aml"},
	{"sanctions compliance", "aml"},
	{"customer due diligence", "kyc"},
	{"client due diligence", "kyc"},
	{"enhanced due diligence", "kyc"},
	{"regulatory reporting", "regulatory-reporting"},
	{"ifrs", "ifrs"},
	{"gaap", "gaap"},
	{"sarbanes-oxley", "sox"},
	{"sox compliance", "sox"},
	{"sox controls", "sox"},

	// Investment.
	{"wealth management", "wealth-management"},
	{"wealth planning", "wealth-management"},
	{"investment management", "investment-management"},
	{"asset allocation", "investment-management"},
	{"portfolio management", "portfolio-management"},
	{"investment analysis", "investment-analysis"},
	{"investment research", "investment-analysis"},
	{"equity research", "investment-analysis"},
	{"fund accounting", "fund-accounting"},
	{"fund administration", "fund-accounting"},
	{"fixed income", "fixed-income"},
	{"derivatives trading", "derivatives"},
	{"derivatives pricing", "derivatives"},
	{"derivative products", "derivatives"}, {"derivatives products", "derivatives"},
	{"equity derivatives", "derivatives"},
	{"credit derivatives", "derivatives"},
	{"otc derivatives", "derivatives"},
	{"fx derivatives", "derivatives"},
	{"interest rate derivatives", "derivatives"},
	{"foreign exchange", "foreign-exchange"},
	{"fx trading", "foreign-exchange"},
	{"capital markets", "capital-markets"},

	// Corporate finance, planning and control.
	{"corporate finance", "corporate-finance"},
	{"structured finance", "corporate-finance"},
	{"leveraged finance", "corporate-finance"},
	{"project finance", "corporate-finance"},
	{"mergers and acquisitions", "mergers-and-acquisitions"},
	{"mergers & acquisitions", "mergers-and-acquisitions"},
	{"m&a", "mergers-and-acquisitions"},
	// Bare "due diligence" is also a figure of speech ("we do our due diligence").
	{"financial due diligence", "due-diligence"},
	{"commercial due diligence", "due-diligence"},
	{"investment due diligence", "due-diligence"},
	{"legal due diligence", "due-diligence"},
	{"technical due diligence", "due-diligence"},
	{"operational due diligence", "due-diligence"},
	{"vendor due diligence", "due-diligence"},
	{"third-party due diligence", "due-diligence"},
	{"m&a due diligence", "due-diligence"},
	{"conduct due diligence", "due-diligence"}, {"conducting due diligence", "due-diligence"},
	{"perform due diligence", "due-diligence"}, {"performing due diligence", "due-diligence"},
	{"due diligence process", "due-diligence"}, {"due diligence processes", "due-diligence"},
	{"due diligence reviews", "due-diligence"}, {"due diligence reports", "due-diligence"},
	{"business valuation", "valuation"}, {"business valuations", "valuation"},
	{"company valuation", "valuation"}, {"company valuations", "valuation"},
	{"enterprise valuation", "valuation"},
	{"valuation model", "valuation"}, {"valuation models", "valuation"},
	{"valuation modeling", "valuation"}, {"valuation modelling", "valuation"},
	{"valuation analysis", "valuation"},
	{"discounted cash flow", "valuation"},
	{"financial analysis", "financial-analysis"},
	{"fp&a", "fp-and-a"},
	{"financial planning and analysis", "fp-and-a"},
	{"financial planning & analysis", "fp-and-a"},
	{"financial forecasting", "financial-planning"},
	{"budget management", "budgeting"},
	{"budget planning", "budgeting"},
	{"p&l", "p-and-l-management"},
	{"profit and loss", "p-and-l-management"},
	{"profit & loss", "p-and-l-management"},
	{"internal audit", "internal-audit"}, {"internal audits", "internal-audit"},
	{"internal auditing", "internal-audit"},
	{"internal control", "internal-controls"}, {"internal controls", "internal-controls"},

	// Insurance.
	{"claims management", "claims-management"},
	{"claims handling", "claims-management"},
	{"claims processing", "claims-management"},
	{"claims adjudication", "claims-management"},
	{"claims adjusting", "claims-management"},
	{"reinsurance", "reinsurance"},
	{"actuarial analysis", "actuarial-analysis"},
	{"actuarial model", "actuarial-analysis"}, {"actuarial models", "actuarial-analysis"},
	{"actuarial modeling", "actuarial-analysis"}, {"actuarial modelling", "actuarial-analysis"},
	{"actuarial pricing", "actuarial-analysis"},
	{"actuarial reserving", "actuarial-analysis"},
	{"actuarial valuation", "actuarial-analysis"}, {"actuarial valuations", "actuarial-analysis"},

	// Half of all postings that say "digital transformation" describe the employer or its market.
	// These name the work; the bare words count on a CV only (resumeAcronyms).
	{"digital transformation strategy", "digital-transformation"},
	{"digital transformation roadmap", "digital-transformation"},
	{"digital transformation program", "digital-transformation"},
	{"digital transformation programs", "digital-transformation"},
	{"digital transformation programme", "digital-transformation"},
	{"digital transformation programmes", "digital-transformation"},
	{"digital transformation project", "digital-transformation"},
	{"digital transformation projects", "digital-transformation"},
	{"lead digital transformation", "digital-transformation"},
	{"leading digital transformation", "digital-transformation"},
}

// financeOneThing are the finance canonicals whose phrases are one thing written in full or cut
// short ("Sarbanes-Oxley", "SOX"), not kinds of a craft.
var financeOneThing = map[string]bool{
	"fp-and-a":                 true,
	"iso-20022":                true,
	"mergers-and-acquisitions": true,
	"p-and-l-management":       true,
	"sox":                      true,
}

// financeTerms is what WithSpellingsOnly leaves out: the finance phrases that name one kind of
// their canonical's craft.
var financeTerms = func() map[string]bool {
	out := make(map[string]bool, len(financePhraseAliases))
	for _, p := range financePhraseAliases {
		if !financeOneThing[p.canonical] {
			out[collapseSeparators(p.alias)] = true
		}
	}
	return out
}()

// companyLines are fixed sentences that name a finance skill and say nothing about the job: what the
// employer is, a duty of everyone who works there, a notice to applicants. Parse reads a posting
// without them, or every posting of a bank would carry the bank's whole trade, a developer's
// included. In 19,000 postings of the 320 biggest finance, insurance and consulting employers
// (2026-12-26) these sentences gave 15% of all finance tags. A CV is read whole
// (WithResumeAcronyms): there the same words are the person's own.
//
// Each line is a pattern over the normalized text in which a space stands for any run of separators.
var companyLines = []string{
	// The employer in its own words.
	`commercial banking, wealth management and private banking, corporate and investment banking,? and capital markets`, // Scotiabank
	`leader in investment banking, consumer and small business banking, commercial banking`,                             // J.P. Morgan
	`investment banking, securities and investment management firm`,                                                     // Goldman Sachs
	`investment banking, securities, investment management and wealth management services`,                              // Morgan Stanley
	`wealth management, investment management, wholesale \(global markets and investment banking\)`,                     // Nomura
	`financial control, operations, risk management and legal support`,                                                  // Nomura
	`corporate and institutional banking, investment solutions and retail banking`,                                      // BNP Paribas
	`personal, corporate and investment banking services`,                                                               // SMBC
	`cross-border capabilities and leading wealth management expertise`,                                                 // Standard Chartered
	`consumer banking group is in a unique position`,                                                                    // DBS
	`market leader in the consumer banking business`,                                                                    // DBS
	`financial and digital banking services`,                                                                            // BDO Unibank
	`flawless execution, sound risk management`,                                                                         // Bank of America
	`leader in risk, reinsurance and capital`,                                                                           // Marsh
	`risk management, insurance, employee benefits, retirement and wealth management`,                                   // HUB International
	`(?:largest|leading) reinsurance compan(?:y|ies)`,                                                                   // Munich Re
	`leading investment management companies`,                                                                           // Vanguard
	`receiving international payments, wise is`,                                                                         // Wise
	`infrastructure of the global capital markets`,                                                                      // DTCC
	`(?:trust|confidence) in (?:the )?capital markets`,                                                                  // auditors
	`results on the p&l`, // Turing

	// A duty of everyone who works there.
	`support pnc.s enterprise risk management framework`,
	`by applying our risk management framework`,                                                                 // BMO
	`risk programs \(credit, market, financial crimes`,                                                          // Wells Fargo
	`adheres? to internal controls, operational procedures and risk management policies`,                        // Truist
	`responsible approach toward risk management`,                                                               // Santander
	`internal control procedures and informing management and/or appropriate officials of potential fraud risk`, // JD's shops
	`driving record\b[^.\n]{0,40}\bunderwriting (?:standards|guidelines|requirements|criteria)`,                 // delivery fleets

	// A notice to applicants.
	`fraud prevention notice`,
	`fraud detection,? to verify applicant`,
}

var companyLineRE = regexp.MustCompile(strings.ReplaceAll(strings.Join(companyLines, "|"), " ", `[-_\s\x{a0}]+`))

// "Chargeback" is also a retailer's deduction from a supplier's invoice and a department's share of
// the cloud bill: 9 of 21 random postings that say it. The other spellings of card-payments name a
// card, an acquirer or merchant services themselves, so they always pass.
var cardPaymentsContextRE = regexp.MustCompile(`\b(?:cards?|issuers?|acquir(?:ing|ers?)|merchant[-_\s]+services|fraud)\b`)

// The interbank network SWIFT against the programming language Swift (casedContextPhrases). In
// capitals it needs payments words in the text; otherwise, right after it, what the network
// carries. An iOS posting may shout the language's name, and a bank's app team writes about payments
// too, so a text that names Apple's tools, Kotlin or the language as such always means the language.
var (
	paymentsContextRE = regexp.MustCompile(`(?i)\b(?:payments?|iso[-_\s]*20022|sepa|rtgs|correspondent[-_\s]+bank(?:s|ing)?|wire[-_\s]+transfers?|trade[-_\s]+finance|letters?[-_\s]+of[-_\s]+credit|remittances?|settlements?|swift[-_\s]+(?:messag(?:es?|ing)|transfers|network))\b`)
	appleContextRE    = regexp.MustCompile(`(?i)\b(?:ios|xcode|swiftui|uikit|objective[-_\s]*c|kotlin|swift[-_\s]+(?:programming|language))\b`)
	swiftMessageRE    = regexp.MustCompile(`\b[Ss]wift[-_\s]+(?:payments?|messag(?:es?|ing)|transfers|network)\b`)
	swiftNetworkRE    = regexp.MustCompile(`\bSWIFT\b|\b[Ss]wift[-_\s]+(?:payments?|messag(?:es?|ing)|transfers|network)\b`)
)
