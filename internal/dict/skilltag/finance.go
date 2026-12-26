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
	// The bare "SWIFT" needs its capitals and a payments context: see maskInterbankSwift.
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

// Company boilerplate that spells a finance skill (phraseGates): a hospital chain's warning about
// fake recruiters ("Fraud prevention notice"), an applicant check ("AI-based fraud detection, to
// verify applicant identity"), an auditor's motto ("build trust in the capital markets") and a
// delivery driver's record that "meets underwriting standards".
var (
	fraudNoticeRE         = regexp.MustCompile(`\bfraud[-_\s]+prevention[-_\s]+notice\b|\bfraud[-_\s]+detection,?[-_\s]+to[-_\s]+verify[-_\s]+applicant`)
	capitalMarketsMottoRE = regexp.MustCompile(`\b(?:trust|confidence)[-_\s]+in[-_\s]+(?:the[-_\s]+)?capital[-_\s]+markets\b`)
	drivingRecordRE       = regexp.MustCompile(`\bdriving[-_\s]+record\b[^.\n]{0,40}\bunderwriting\b`)
)

// swiftNetworkRE is the interbank network SWIFT: in capitals, or beside what it carries.
var swiftNetworkRE = regexp.MustCompile(`\bSWIFT\b|\b[Ss]wift[-_\s]+(?:payments?|messag(?:es?|ing)|transfers|network)\b`)

// swiftPaymentsContextRE and appleContextRE decide what "SWIFT" in capitals names. An iOS posting
// may shout the language's name, and a bank's app team writes about payments too.
var (
	swiftPaymentsContextRE = regexp.MustCompile(`(?i)\b(?:payments?|iso[-_\s]*20022|sepa|rtgs|correspondent[-_\s]+bank(?:s|ing)?|wire[-_\s]+transfers?|trade[-_\s]+finance|letters?[-_\s]+of[-_\s]+credit|remittances?|settlements?)\b`)
	appleContextRE         = regexp.MustCompile(`(?i)\b(?:ios|xcode|swiftui|uikit|objective[-_\s]*c|kotlin)\b`)
)

// maskInterbankSwift blanks the network's name, so that the word pass does not read it as the
// programming language. ok says whether the text names the network.
func maskInterbankSwift(cased string) (masked string, ok bool) {
	// Few descriptions hold the word at all, and looking for it is far cheaper than the patterns.
	if !strings.Contains(cased, "SWIFT") && !strings.Contains(cased, "wift") {
		return cased, false
	}
	if !swiftNetworkRE.MatchString(cased) || appleContextRE.MatchString(cased) || !swiftPaymentsContextRE.MatchString(cased) {
		return cased, false
	}
	return swiftNetworkRE.ReplaceAllString(cased, " "), true
}
