package sources

// StatesEducationLevel reports whether a provider's adapter fills Job.EducationLevel from the
// platform's own picklist (Profession.hu, Saramin, X5) rather than leaving it to the
// description matcher. A re-derive of a STORED row (internal/ingest/rederive) has no picklist
// at hand, so for these providers the stored value is the only copy of what it said.
func StatesEducationLevel(provider string) bool {
	switch provider {
	case "profession", "saramin", "x5":
		return true
	}
	return false
}

// StatesEnglishLevel is StatesEducationLevel for Job.EnglishLevel, which only Profession.hu
// states.
func StatesEnglishLevel(provider string) bool {
	return provider == "profession"
}
