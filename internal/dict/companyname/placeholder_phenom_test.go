package companyname

import "testing"

// The first five site names are what live Phenom sites stated on 2026-12-31, and so is the "J".
func TestPlaceholderPhenomUsesTheSiteName(t *testing.T) {
	const board = "careers.example.com"
	for siteName, want := range map[string]string{
		"Circle K":                            "Circle K",
		"Tate &amp; Lyle":                     "Tate & Lyle",
		"Welbehealth LLC  DsUpgradeBackUp":    "Welbehealth LLC", // the platform's mark on a restored site
		"Freddie Mac Careers Careers Careers": "Freddie Mac",
		"AAA Careers  DsUpgradeBackUp":        "AAA",
		"Careers | Acme":                      "Acme",
		"Careers at Acme":                     "Acme",
		"A|B Company":                         "", // would be stored as "A"
		"A&amp;#124;B Company":                "",
		"J":                                   "", // cut short; it names nobody
		"Our Careers | Phenom":                "",
		"Careers":                             "",
		"":                                    "",
	} {
		reg := NewPlaceholderRegistry(fakeHTTP{
			"https://" + board + "/": `<title>Join Our Team</title><meta property="og:site_name" content="` + siteName + `" />`,
		})
		if got := storedName(t, reg, "phenom", board); got != want {
			t.Errorf("stored name of %q = %q, want %q", siteName, got, want)
		}
	}
}

func TestPlaceholderGr8PeopleUsesTheJobListTitle(t *testing.T) {
	const board = "careers.gr8people.com"
	for title, want := range map[string]string{
		"Search Careers at T. Rowe Price":          "T. Rowe Price",
		"Search Careers at Randstad North America": "Randstad North America",
		"\n Search Careers at All&#x27;s Well \n":  "All's Well",
		"Search Careers at G|M Interiors":          "", // would be stored as "G"
		"Search Careers at G&#124;M Interiors":     "",
		"Search Careers at G&amp;#124;M Interiors": "",
		"Search Careers at Careers":                "",
		"Search Global Careers":                    "",
		"GR8 People - 404":                         "", // a tenant that is gone
		"":                                         "",
	} {
		reg := NewPlaceholderRegistry(fakeHTTP{"https://" + board + "/jobs": "<title>" + title + "</title>"})
		if got := storedName(t, reg, "gr8people", board); got != want {
			t.Errorf("stored name of %q = %q, want %q", title, got, want)
		}
	}
}
