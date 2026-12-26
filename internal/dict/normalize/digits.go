package normalize

// AllDigits reports whether s is a non-empty run of ASCII digits.
func AllDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return s != ""
}
