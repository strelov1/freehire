package certifications

// curatedProfessional holds the project management, finance, safety and other professions.
var curatedProfessional = []issuerProgrammes{
	{"PMI", []programme{
		{
			slug: "pmp", name: "Project Management Professional (PMP)",
			category: CategoryProjectManagement, level: LevelProfessional,
			url:     "https://www.pmi.org/certifications/project-management-pmp",
			skills:  []string{"project management"},
			summary: "Leading projects with predictive, agile and hybrid approaches. Requires project leadership experience.",
		},
	}},
	{"Scrum Alliance", []programme{
		{
			slug: "scrum-master", name: "Certified ScrumMaster (CSM)",
			category: CategoryAgile, level: LevelFoundational,
			url:     "https://www.scrumalliance.org/get-certified/scrum-master-track/certified-scrummaster",
			skills:  []string{"scrum", "agile"},
			summary: "The Scrum Master role and how a Scrum team works.",
		},
		{
			slug: "cspo", name: "Certified Scrum Product Owner (CSPO)",
			category: CategoryAgile, level: LevelFoundational,
			url:     "https://www.scrumalliance.org/get-certified/product-owner-track/certified-scrum-product-owner",
			skills:  []string{"scrum", "agile"},
			summary: "The Product Owner role: backlog, value and stakeholders.",
		},
	}},
	{"Scrum.org", []programme{
		{
			slug: "pspo", name: "Professional Scrum Product Owner (PSPO I)",
			category: CategoryAgile, level: LevelFoundational,
			url:     "https://www.scrum.org/assessments/professional-scrum-product-owner-i-certification",
			skills:  []string{"scrum", "agile"},
			summary: "Assessment on product ownership in Scrum.",
		},
	}},
	{"Scaled Agile", []programme{
		{
			slug: "safe-agilist", name: "SAFe Agilist",
			category: CategoryAgile, level: LevelAssociate,
			url:     "https://scaledagile.com/certification/safe-agilist/",
			skills:  []string{"safe", "agile"},
			summary: "Leading an enterprise with the Scaled Agile Framework.",
		},
	}},
	{"PeopleCert", []programme{
		{
			slug: "itil", name: "ITIL",
			category: CategoryOther, level: "",
			url:     "https://www.peoplecert.org/browse-certifications/it-governance-and-service-management/ITIL-1",
			skills:  []string{"itil"},
			summary: "The ITIL framework for managing IT services, from the Foundation level up.",
		},
		{
			slug: "prince2", name: "PRINCE2 Project Management",
			category: CategoryProjectManagement, level: "",
			url:     "https://www.peoplecert.org/browse-certifications/project-programme-and-portfolio-management/PRINCE2-2",
			skills:  []string{"project management"},
			summary: "The PRINCE2 method for running projects.",
		},
	}},
	{"CFA Institute", []programme{
		{
			slug: "cfa", name: "Chartered Financial Analyst (CFA)",
			category: CategoryFinance, level: LevelExpert,
			url:     "https://www.cfainstitute.org/programs/cfa-program",
			skills:  []string{"finance"},
			summary: "Investment analysis and portfolio management, in three exam levels.",
		},
	}},
	{"AICPA", []programme{
		{
			slug: "cpa", name: "Certified Public Accountant (CPA)",
			category: CategoryFinance, level: LevelProfessional,
			url:     "https://www.aicpa-cima.com/resources/landing/cpa-exam",
			skills:  []string{"accounting", "audit"},
			summary: "US licence for public accounting. State boards grant it.",
		},
	}},
	{"GARP", []programme{
		{
			slug: "frm", name: "Financial Risk Manager (FRM)",
			category: CategoryFinance, level: LevelProfessional,
			url:     "https://www.garp.org/frm",
			skills:  []string{"risk management", "finance"},
			summary: "Measuring and managing financial risk.",
		},
	}},
	{"IMA", []programme{
		{
			slug: "cma", name: "Certified Management Accountant (CMA)",
			category: CategoryFinance, level: LevelProfessional,
			url:     "https://www.imaglobal.org/",
			skills:  []string{"accounting", "finance"},
			summary: "Management accounting and financial planning.",
		},
	}},
	{"ACCA", []programme{
		{
			slug: "acca", name: "ACCA Qualification",
			category: CategoryFinance, level: LevelProfessional,
			url:     "https://www.accaglobal.com/gb/en/qualifications/glance/acca/overview.html",
			skills:  []string{"accounting"},
			summary: "International qualification for professional accountants.",
		},
	}},
	{"The IIA", []programme{
		{
			slug: "cia", name: "Certified Internal Auditor (CIA)",
			category: CategoryFinance, level: LevelProfessional,
			url:     "https://www.theiia.org/en/certifications/cia/",
			skills:  []string{"audit"},
			summary: "Planning and performing internal audits.",
		},
	}},
	{"CFP Board", []programme{
		{
			slug: "cfp", name: "Certified Financial Planner (CFP)",
			category: CategoryFinance, level: LevelProfessional,
			url:     "https://www.cfp.net/certification-process",
			skills:  []string{"finance"},
			summary: "Personal financial planning.",
		},
	}},
	{"NEBOSH", []programme{
		{
			slug: "nebosh", name: "NEBOSH",
			category: CategorySafety, level: "",
			url:     "https://www.nebosh.org.uk/qualifications/",
			skills:  []string{"occupational health and safety"},
			summary: "Health, safety and environment qualifications, including the International General Certificate.",
		},
	}},
	{"IOSH", []programme{
		{
			slug: "iosh", name: "IOSH",
			category: CategorySafety, level: "",
			url:     "https://iosh.com/qualifications-and-courses",
			skills:  []string{"occupational health and safety"},
			summary: "Courses and qualifications of the Institution of Occupational Safety and Health, including Managing Safely.",
		},
	}},
	{"BCSP", []programme{
		{
			slug: "csp", name: "Certified Safety Professional (CSP)",
			category: CategorySafety, level: LevelProfessional,
			url:     "https://www.bcsp.org/certified-safety-professional-csp",
			skills:  []string{"occupational health and safety"},
			summary: "Advanced credential for safety practitioners.",
		},
	}},
	{"Board for Global EHS Credentialing", []programme{
		{
			slug: "cih", name: "Certified Industrial Hygienist (CIH)",
			category: CategorySafety, level: LevelProfessional,
			url:     "https://gobgc.org/cih/",
			skills:  []string{"occupational health and safety"},
			summary: "Recognising and controlling health hazards at work.",
		},
	}},
	{"IHMM", []programme{
		{
			slug: "chmm", name: "Certified Hazardous Materials Manager (CHMM)",
			category: CategorySafety, level: LevelProfessional,
			url:     "https://ihmm.org/chmm/",
			skills:  []string{"occupational health and safety"},
			summary: "Managing hazardous materials.",
		},
	}},
	{"OSHA", []programme{
		{
			slug: "hazwoper", name: "HAZWOPER",
			category: CategorySafety, level: "",
			url:     "https://www.osha.gov/laws-regs/regulations/standardnumber/1910/1910.120",
			skills:  []string{"occupational health and safety"},
			summary: "Training OSHA standard 1910.120 requires for hazardous waste and emergency response work. Training providers issue the certificate.",
		},
	}},
	{"CIPS", []programme{
		{
			slug: "cips", name: "CIPS qualifications",
			category: CategoryOther, level: "",
			url:     "https://www.cips.org/qualifications",
			skills:  []string{"procurement"},
			summary: "Procurement and supply qualifications of the Chartered Institute of Procurement and Supply.",
		},
	}},
	{"SMRP", []programme{
		{
			slug: "cmrp", name: "Certified Maintenance and Reliability Professional (CMRP)",
			category: CategoryOther, level: LevelProfessional,
			url:     "https://smrp.org/certification/cmrp-certification/",
			skills:  nil,
			summary: "Maintenance, reliability and physical asset management.",
		},
	}},
	{"SHRM", []programme{
		{
			slug: "shrm-cp", name: "SHRM Certified Professional (SHRM-CP)",
			category: CategoryOther, level: LevelProfessional,
			url:     "https://www.shrm.org/credentials/certification/shrm-cp",
			skills:  []string{"human resources"},
			summary: "Human resources practice and competencies.",
		},
	}},
	{"HRCI", []programme{
		{
			slug: "phr", name: "Professional in Human Resources (PHR)",
			category: CategoryOther, level: LevelProfessional,
			url:     "https://www.hrci.org/certifications/individual-certifications/phr",
			skills:  []string{"human resources"},
			summary: "Technical and operational side of human resources.",
		},
	}},
}
