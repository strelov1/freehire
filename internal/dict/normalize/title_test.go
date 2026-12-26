package normalize

import "testing"

func TestDecodeTextTurnsHTMLCodesIntoCharacters(t *testing.T) {
	for in, want := range map[string]string{
		"Business Development &amp; Growth":     "Business Development & Growth",
		"French&lt;&gt;Kinyarwanda Interpreter": "French<>Kinyarwanda Interpreter",
		"Employ&eacute; Polyvalent (H/F)":       "Employé Polyvalent (H/F)",
		"Driver&#39;s Mate &#8211; Leeds":       "Driver's Mate – Leeds",
		"Chef&nbsp;de&#xA0;partie":              "Chef de partie", // a no-break space becomes a plain one
		"R&amp;amp;D Manager":                   "R&D Manager",    // encoded twice
		"R&D Engineer":                          "R&D Engineer",
		"AT&T Sales  Rep":                       "AT&T Sales  Rep", // no code, returned as it is
		"HR &paralegal":                         "HR &paralegal",
		"Smith &ltd; Driver":                    "Smith &ltd; Driver", // no such code, though "&lt" is one
		"C&num;&semi; .NET":                     "C#; .NET",
		"Levi Strauss &Amp; Co":                 "Levi Strauss & Co",
	} {
		if got := DecodeText(in); got != want {
			t.Errorf("DecodeText(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCleanTitleStripsFormatCharacters(t *testing.T) {
	for in, want := range map[string]string{
		"Rei\u00adni\u00adgungs\u00adkraft (m/w/d)": "Reinigungskraft (m/w/d)", // soft hyphen
		"Sach\u00adbe\u00adar\u00adbei\u00adter/in": "Sachbearbeiter/in",
		"Senior\u200bJava Entwickler":               "Senior Java Entwickler", // a zero-width space separates words
		"\ufeffKoch (m/w/d)":                        "Koch (m/w/d)",           // byte-order mark
		"Erzieher\u2060in":                          "Erzieherin",             // word joiner
		"Software Engineer":                         "Software Engineer",
		"Gesundheits- und Krankenpfleger":           "Gesundheits- und Krankenpfleger",
	} {
		if got := CleanTitle(in); got != want {
			t.Errorf("CleanTitle(%q) = %q, want %q", in, got, want)
		}
	}
}
