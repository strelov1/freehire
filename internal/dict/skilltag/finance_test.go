package skilltag

import (
	"slices"
	"testing"
)

// Every canonical of the finance vocabulary, in the words live postings use.
func TestParse_FinanceCraft(t *testing.T) {
	cases := []struct{ text, want string }{
		{"10 years in retail banking.", "retail-banking"},
		{"Our Commercial Banking team serves mid-size firms.", "corporate-banking"},
		{"Private banking clients in Geneva.", "private-banking"},
		{"Two years in investment banking.", "investment-banking"},
		{"Grow the use of mobile banking and self-service.", "digital-banking"},
		{"Launch open banking APIs.", "open-banking"},
		{"Migrate the core-banking platform.", "core-banking"},
		{"Structure Sharia-compliant products.", "islamic-finance"},
		{"Sell transaction banking to corporates.", "corporate-banking"},
		{"Manage correspondent banking relationships.", "payment-systems"},
		{"Issue letters of credit and guarantees.", "trade-finance"},
		{"Own corporate treasury for the group.", "treasury-management"},
		{"Integrate payment gateways and payment rails.", "payment-systems"},
		{"Know the rules of the card schemes.", "card-payments"},
		{"Lead card issuing and acquiring.", "card-payments"},
		{"Merchant acquiring in five countries.", "card-payments"},
		{"Apple Pay and other digital wallets.", "payment-systems"},
		{"Roll out real-time payments.", "payment-systems"},
		{"Cross-border payments and remittances.", "payment-systems"},
		{"Migrate messages to ISO 20022.", "iso-20022"},
		{"Handle credit card chargebacks.", "card-payments"},
		{"Enterprise risk management framework.", "risk-management"},
		{"Set limits for credit risk.", "credit-risk"},
		{"Market risk reporting (VaR).", "risk-management"},
		{"Asset-liability management for the bank.", "risk-management"},
		{"Operational risk events and controls.", "risk-management"},
		{"Credit appraisal of SME borrowers.", "credit-risk"},
		{"Build credit scorecards.", "credit-risk"},
		{"Commercial underwriting authority.", "underwriting"},
		{"Assess each driving record during underwriting.", "underwriting"},
		{"Loan processing from application to closing.", "lending"},
		{"Loan servicing and escrow.", "lending"},
		{"Residential mortgage lending.", "mortgage-lending"},
		{"SME lending and working capital.", "lending"},
		{"Consumer lending products.", "lending"},
		{"Fraud detection and prevention in payments.", "fraud-prevention"},
		{"Review transaction monitoring alerts.", "aml"},
		{"Sanctions screening against OFAC lists.", "aml"},
		{"Prevent financial crime.", "aml"},
		{"Perform enhanced due diligence on clients.", "kyc"},
		{"Regulatory reporting to the ECB.", "regulatory-reporting"},
		{"Accounts under IFRS 9.", "ifrs"},
		{"Accounts under US GAAP.", "gaap"},
		{"Test SOX controls each quarter.", "sox"},
		{"Audits under SOX.", "sox"},
		{"Wealth management for families.", "wealth-management"},
		{"Institutional investment management.", "investment-management"},
		{"Portfolio management of 40 loans.", "portfolio-management"},
		{"Strategic asset allocation.", "investment-management"},
		{"Publish investment research.", "investment-analysis"},
		{"Fund administration for private funds.", "fund-accounting"},
		{"Equity research on banks.", "investment-analysis"},
		{"Trade fixed income products.", "fixed-income"},
		{"Price OTC derivatives.", "derivatives"},
		{"Foreign exchange and money markets.", "foreign-exchange"},
		{"Capital markets transactions.", "capital-markets"},
		{"Corporate finance advisory.", "corporate-finance"},
		{"Structured finance and securitisation.", "corporate-finance"},
		{"Leveraged finance deals.", "corporate-finance"},
		{"Project finance for power plants.", "corporate-finance"},
		{"Advise on M&amp;A.", "mergers-and-acquisitions"},
		{"Mergers and acquisitions experience.", "mergers-and-acquisitions"},
		{"Run commercial due diligence.", "due-diligence"},
		{"Build discounted cash flow and valuation models.", "valuation"},
		{"Financial analysis of new stores.", "financial-analysis"},
		{"Lead FP&A for the region.", "fp-and-a"},
		{"Full P&L responsibility.", "p-and-l-management"},
		{"Own the profit and loss of the unit.", "p-and-l-management"},
		{"Budget management for two departments.", "budgeting"},
		{"Financial forecasting for the group.", "financial-planning"},
		{"Internal audit plan.", "internal-audit"},
		{"Design internal controls.", "internal-controls"},
		{"Claims handling for motor policies.", "claims-management"},
		{"Treaty reinsurance.", "reinsurance"},
		{"Actuarial pricing and reserving.", "actuarial-analysis"},
		{"Lead the digital transformation strategy.", "digital-transformation"},
	}
	covered := map[string]bool{}
	for _, tc := range cases {
		covered[tc.want] = true
		if got := Parse(tc.text); !slices.Contains(got, tc.want) {
			t.Errorf("Parse(%q) = %v, want it to contain %q", tc.text, got, tc.want)
		}
	}
	for _, p := range financePhraseAliases {
		if !covered[p.canonical] {
			t.Errorf("no witness for %q", p.canonical)
		}
	}
}

func TestParse_FinanceBoilerplateIsNoSkill(t *testing.T) {
	cases := []struct{ text, not string }{
		{"Fraud prevention notice: prospective applicants should be vigilant.", "fraud-prevention"},
		{"We use automated tools, including AI-based fraud detection, to verify applicant identity.", "fraud-prevention"},
		{"We build trust in the capital markets.", "capital-markets"},
		{"A driving record which meets underwriting standards.", "underwriting"},
		{"Our clients trust us with their digital transformation.", "digital-transformation"},
		{"Bonus payments twice a year.", "payment-systems"},
		{"IT asset management.", "investment-management"},
		{"We do our due diligence.", "due-diligence"},
		{"Red Sox tickets and warm sox.", "sox"},
		{"Resolve customer deductions, chargebacks and factoring.", "card-payments"},
		{"Showback/chargeback across cloud accounts.", "card-payments"},
		// A duty of the trade vouches for no technology.
		{"Own the P&L in retail banking and react to change with our AI vision.", "react"},
		{"Own the P&L in retail banking and react to change with our AI vision.", "ai"},
	}
	for _, tc := range cases {
		if got := Parse(tc.text); slices.Contains(got, tc.not) {
			t.Errorf("Parse(%q) = %v, must not contain %q", tc.text, got, tc.not)
		}
	}
	if got := Parse("Handle chargebacks and fraud claims."); !slices.Contains(got, "card-payments") {
		t.Errorf("a chargeback beside fraud = %v, want card-payments", got)
	}
}

// A bank's sentence about itself puts no skill on its developers' postings, and hides none that the
// posting asks for elsewhere. On a CV the same words are the person's own.
func TestParse_CompanyLinesNameNoSkill(t *testing.T) {
	lines := []string{
		"A broad range of products, including personal and commercial banking, wealth management and private banking,\ncorporate and investment banking, and capital markets.",
		"Today we are a leader in investment banking, consumer and small business banking, commercial banking and asset management.",
		"Founded in 1869, we are a leading global investment banking, securities and investment management firm.",
		"Four business divisions: Wealth Management, Investment Management, Wholesale (Global Markets and Investment Banking), and Banking.",
		"World-class capabilities in financial control, operations, risk management and legal support.",
		"Our strategy combines cross-border capabilities and leading wealth management expertise.",
		"DBS Consumer Banking Group is in a\u00a0unique position to help our customers.",
		"Marsh is a global leader in risk, reinsurance and capital, people and investments.",
		"Deliver measurable impact, and drive lasting results on the P&amp;L.",
		"Ensure they adhere to and support PNC’s Enterprise Risk Management Framework.",
		"Accountable for all applicable risk programs (Credit, Market, Financial Crimes, Operational).",
		"Ensuring the effectiveness of internal control procedures and informing management and/or appropriate officials of potential fraud risk.",
	}
	for _, line := range lines {
		if got := Parse(line); len(got) != 0 {
			t.Errorf("Parse(%q) = %v, want nothing", line, got)
		}
		if got := Parse(line, WithResumeAcronyms()); len(got) == 0 {
			t.Errorf("Parse(%q) on a CV = nothing, want its skill", line)
		}
	}
	text := lines[0] + " You bring experience in investment banking."
	if got := Parse(text); !slices.Equal(got, []string{"investment-banking"}) {
		t.Errorf("Parse(%q) = %v, want investment-banking alone", text, got)
	}
	text = "Lead operations, risk management and legal support."
	if got := Parse(text); !slices.Equal(got, []string{"risk-management"}) {
		t.Errorf("Parse(%q) = %v, want risk-management", text, got)
	}
}

// Two kinds of a craft share a skill, and WithSpellingsOnly takes neither for the other.
func TestWithSpellingsOnly_TellsKindsApart(t *testing.T) {
	text := "Market risk, sanctions screening, Know Your Customer and k8s."
	if got := Parse(text, WithSpellingsOnly()); !slices.Equal(got, []string{"kubernetes", "kyc"}) {
		t.Errorf("Parse(%q) = %v, want kubernetes and kyc", text, got)
	}
	for _, term := range []string{"Operational risk", "operational-risk", "Operational risk 2024", "Customer due diligence"} {
		if got := Canonicalize([]string{term}, WithSpellingsOnly()); got != nil {
			t.Errorf("Canonicalize(%q) = %v, want nothing", term, got)
		}
		if got := Canonicalize([]string{term}); len(got) != 1 {
			t.Errorf("Canonicalize(%q) = %v without the option, want its skill", term, got)
		}
	}
	// SWIFT is one payment system, and still no programming language.
	text = "Reconciled SWIFT messages in ISO 20022 with k8s."
	if got := Parse(text, WithSpellingsOnly()); !slices.Equal(got, []string{"iso-20022", "kubernetes"}) {
		t.Errorf("Parse(%q) = %v, want iso-20022 and kubernetes", text, got)
	}
}

// A name written in full or cut short is the same thing, so WithSpellingsOnly keeps it.
func TestWithSpellingsOnly_KeepsTwoSpellingsOfOneThing(t *testing.T) {
	for long, short := range map[string]string{
		"Sarbanes-Oxley":                  "SOX",
		"Financial Planning and Analysis": "FP&A",
		"Mergers & Acquisitions":          "M&A",
		"Profit and loss":                 "P&L",
	} {
		full, cut := Canonicalize([]string{long}, WithSpellingsOnly()), Canonicalize([]string{short}, WithSpellingsOnly())
		if len(full) != 1 || !slices.Equal(full, cut) {
			t.Errorf("Canonicalize(%q) = %v and Canonicalize(%q) = %v, want one skill", long, full, short, cut)
		}
	}
}

// On a CV the bare words are work the person did, not an employer's pitch.
func TestParse_DigitalTransformationOnACV(t *testing.T) {
	for _, text := range []string{
		"Skills: Digital Transformation, Payments",
		"led digital transformation of the branch network",
		"Digital transformation of the branch network",
		"DIGITAL TRANSFORMATION",
	} {
		if got := Parse(text, WithResumeAcronyms()); !slices.Contains(got, "digital-transformation") {
			t.Errorf("Parse(%q) on a CV = %v, want digital-transformation", text, got)
		}
	}
}

// SWIFT is the interbank network in a payments text and the programming language elsewhere.
func TestParse_InterbankSwift(t *testing.T) {
	const network, language = "payment-systems", "swift"
	cases := []struct {
		text      string
		want, not string
	}{
		{"Java services for SEPA, RTGS and SWIFT.", network, language},
		{"Payments operations in SWIFT, with SQL. Ensure swift resolution of cases.", network, language},
		{"Java developer for cross-border & Swift payments.", network, language},
		{"Java services for SWIFT messaging.", network, language},
		{"Swift, Kotlin and Java for our payments app.", language, network},
		{"IOS DEVELOPER: SWIFT, XCODE. Build the payments app.", language, network},
		{"Senior Swift engineer, SwiftUI, card payments.", language, network},
	}
	for _, tc := range cases {
		got := Parse(tc.text)
		if !slices.Contains(got, tc.want) || slices.Contains(got, tc.not) {
			t.Errorf("Parse(%q) = %v, want %q and not %q", tc.text, got, tc.want, tc.not)
		}
	}
	const list = "Java\nswift payments"
	if got := Parse(list, WithSkillList()); !slices.Equal(got, []string{"java", network}) {
		t.Errorf("Parse(%q) as a skill list = %v, want java and %q", list, got, network)
	}
}

// A text may name the network and the language: both count.
func TestParse_InterbankSwiftBesideTheLanguage(t *testing.T) {
	const text = "Use the SWIFT programming language and Java to integrate SWIFT payments."
	for _, want := range []string{"payment-systems", "swift"} {
		if got := Parse(text); !slices.Contains(got, want) {
			t.Errorf("Parse(%q) = %v, want it to contain %q", text, got, want)
		}
	}
}
