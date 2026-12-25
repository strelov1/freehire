package classify

// productLeadershipTable closes categoryTable, behind the CJK blocks, so it files only titles
// nothing else placed. The head, director, VP and chief of the product craft never say "product
// manager", so they resolved nothing and sat in other (2026-12-16: 969 of 1,353 open "Head of
// Product" postings).
//
// A prefixed form swallows the function after it ("Head of Product Security", "Vice President,
// Product Control"), so those "product X" pairs are pinned first. The ones naming no single craft
// stay unresolved: product engineering and development are hardware as often as software. A bare
// "CPO" is no alias: most such titles are the prosthetist-orthotist credential.
var productLeadershipTable = []aliasEntry{
	// The pinned "product X" pairs.
	{"product security", "security"},
	{"product control", "finance"},
	{"product tax", "finance"},
	{"head of product costing", "finance"},
	{"product counsel", "legal"},
	{"product legal", "legal"},
	{"product analytics", "data_analytics"},
	{"product engineering", categoryNone},
	{"product development", categoryNone},
	{"product compliance", categoryNone},
	{"product quality", categoryNone},
	{"product training", categoryNone},
	{"product solution", categoryNone},
	{"product solutions", categoryNone},
	{"product test", categoryNone},
	{"product lead engineer", categoryNone},

	// The leadership titles.
	{"product management", "product"},
	{"head of product", "product"},
	{"director of product", "product"},
	{"director, product", "product"},
	{"director - product", "product"},
	{"product director", "product"},
	{"vp of product", "product"},
	{"vp product", "product"},
	{"vp, product", "product"},
	{"vice president of product", "product"},
	{"vice president, product", "product"},
	{"chief product", "product"},
	{"product lead", "product"},
	{"product leader", "product"},
	{"product team lead", "product"},
	{"директор по продукту", "product"},
	{"руководитель продукта", "product"},
}
