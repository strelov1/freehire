package certifications

// The phrase that finds each certification's postings, by slug. The site's search does not
// treat a quoted phrase as one (it requires each word somewhere, in any order), so most
// multi-word names match postings that never name the programme.
//
// A phrase is listed only when at least 90% of a sample of 12 or more full descriptions
// found by it name this certification. The comment is that measurement, taken on
// 2027-01-01: postings that name it, out of those read, and how many the search found.
// A short code that means something else too (CSM, CSP, CMA, FRM) carries a second word,
// or has no phrase where no second word reaches 90%.
var (
	curatedPhrases = map[string]string{
		"cka":                "CKA Kubernetes",                 // 24/24 of 638
		"ckad":               "CKAD",                           // 24/24 of 321
		"cks":                "CKS Kubernetes",                 // 23/23 of 191
		"lfcs":               "LFCS Linux",                     // 20/20 of 20
		"comptia-cysa-plus":  "CySA+ security",                 // 24/24 of 541
		"comptia-securityx":  "SecurityX",                      // 24/24 of 60
		"cissp":              "CISSP",                          // 24/24 of 20373
		"ccsp":               "CCSP",                           // 22/24 of 854
		"sscp":               "SSCP security",                  // 21/21 of 351
		"cgrc":               "CGRC security",                  // 23/24 of 31
		"csslp":              "CSSLP",                          // 24/24 of 190
		"cisa":               "CISA audit",                     // 24/24 of 1389
		"cism":               "CISM",                           // 24/24 of 11019
		"crisc":              "CRISC",                          // 24/24 of 754
		"cgeit":              "CGEIT",                          // 24/24 of 74
		"cdpse":              "CDPSE",                          // 23/24 of 46
		"ccna":               "CCNA",                           // 23/24 of 8934
		"ccnp":               "CCNP",                           // 24/24 of 6632
		"ccie":               "CCIE",                           // 24/24 of 1110
		"ccna-cybersecurity": "CyberOps Associate",             // 15/15 of 15
		"pmp":                "PMP",                            // 22/24 of 25016
		"cspo":               "CSPO",                           // 22/24 of 286
		"pspo":               "PSPO",                           // 22/24 of 194
		"safe-agilist":       "SAFe Agilist",                   // 23/24 of 88
		"itil":               "ITIL",                           // 24/24 of 34146
		"prince2":            "PRINCE2 project",                // 24/24 of 6505
		"rhcsa":              "RHCSA",                          // 24/24 of 365
		"rhce":               "RHCE",                           // 24/24 of 383
		"oscp":               "OSCP",                           // 24/24 of 1101
		"oswe":               "OSWE",                           // 17/17 of 228
		"osep":               "OSEP",                           // 23/23 of 182
		"gsec":               "GSEC security",                  // 24/24 of 334
		"ceh":                "CEH",                            // 24/24 of 1567
		"cfa":                "CFA finance",                    // 23/24 of 3092
		"cpa":                "Certified Public Accountant",    // 22/24 of 1562
		"acca":               "ACCA",                           // 24/24 of 7990
		"cia":                "CIA audit",                      // 22/24 of 1151
		"cfp":                "CFP financial planning",         // 24/24 of 618
		"nebosh":             "NEBOSH",                         // 24/24 of 1812
		"iosh":               "IOSH",                           // 24/24 of 853
		"cih":                "Certified Industrial Hygienist", // 16/16 of 103
		"chmm":               "CHMM",                           // 24/24 of 69
		"hazwoper":           "HAZWOPER",                       // 24/24 of 606
		"cips":               "CIPS procurement",               // 24/24 of 326
		"cmrp":               "CMRP",                           // 24/24 of 136
		"shrm-cp":            "SHRM-CP",                        // 24/24 of 436
	}
	microsoftPhrases = map[string]string{
		"azure-administrator":       "AZ-104", // 23/24 of 626
		"azure-solutions-architect": "AZ-305", // 20/22 of 354
		"modern-desktop":            "MD-102", // 22/24 of 246
	}
)

// SearchPhrase is the verified search phrase of a certification, "" when it has none: its
// page then shows no count and no search link.
func SearchPhrase(slug string) string {
	if p, ok := curatedPhrases[slug]; ok {
		return p
	}
	return microsoftPhrases[slug]
}
