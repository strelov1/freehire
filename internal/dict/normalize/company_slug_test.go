package normalize

import "testing"

// TestCompanySlug pins the catalogue's company-key rule.
//
// The cases fall into two groups. Most guard behaviour that already holds and must survive
// the move to field-level tokenization — the repeating strip that reduces "Acme GmbH & Co.
// KG" to one word, and the names that must NOT be stripped at all. The punctuated forms are
// the reason the tokenization changes: a form is recognised by its ASCII letters, so "B.V."
// is the `bv` token, which a check against Slug's hyphenated output ("booking-b-v") can
// never see.
func TestCompanySlug(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"trailing legal form", "RingCentral, Inc.", "ringcentral"},
		{"no space before the form", "Sun Technologies,Inc.", "sun-technologies"},
		{"hyphen before the form", "Hapag-Lloyd AG", "hapag-lloyd"},
		{"punctuated legal form", "Booking B.V.", "booking"},
		{"punctuated romance form", "Acme S.A.", "acme"},
		{"punctuated nordic form", "Trafalgar A/S", "trafalgar"},
		{"compound form strips whole, stepping over the ampersand", "Acme GmbH & Co. KG", "acme"},
		{"ampersand company form", "Tiffany & Co.", "tiffany"},
		{"strip stops at a word that is not a form", "Acme Holdings Ltd", "acme-holdings"},
		{"form word inside a name is kept", "Limited Brands", "limited-brands"},
		{"a name that is only a form is not erased", "Limited", "limited"},
		{"no form to strip", "Yandex", "yandex"},
		// An apostrophe is not a word break, so it must not become one in the key. Slug turns
		// "Kohl's" into kohl-s, and once the canon is DERIVED from the name that artefact
		// could no longer lose to the clean sibling spelling — it elected kohl-s over kohls
		// across 2,939 postings.
		{"possessive apostrophe", "Kohl's", "kohls"},
		{"possessive apostrophe, US style", "Domino's", "dominos"},
		{"apostrophe inside a name", "Brink's Incorporated", "brinks"},
		{"typographic apostrophe", "Macy\u2019s", "macys"},
		// A feed's HTML code is the character it stands for, not a word of the name.
		{"coded ampersand", "Barnes &amp; Noble", "barnes-noble"},
		{"coded ampersand before a form", "Tiffany &amp; Co.", "tiffany"},
		{"coded apostrophe", "Kohl&#39;s", "kohls"},
		{"coded no-break space", "Acme&nbsp;Ltd", "acme"},
		{"an ampersand that starts no code", "AT&T; Inc", "at-t"},
		{"a symbol word is not part of the key", "Acme ™", "acme"},
		{"a non-latin word is kept and transliterated", "Яндекс ООО", "iandeks-ooo"},
		// Japanese writes the form with no space, on either side of the name; before it was
		// matched literally, 株式会社 was romanised as Chinese into "zhu-shi-hui-she". It is
		// kept as a Latin mark rather than dropped, so a Japanese firm never lands on a foreign
		// namesake's key, and every spelling of the same form lands on the same mark.
		{"japanese form as a prefix", "株式会社Speee", "speee-kk"},
		{"japanese form as a suffix", "Speee株式会社", "speee-kk"},
		{"japanese abbreviated form, full-width brackets", "（株）Speee", "speee-kk"},
		{"japanese abbreviated form, half-width brackets", "Speee(株)", "speee-kk"},
		{"japanese abbreviated form, one character", "㈱Speee", "speee-kk"},
		{"japanese form with a full-width space", "株式会社\u3000Kaizen Platform", "kaizen-platform-kk"},
		{"japanese limited company has its own mark", "有限会社Acme", "acme-yk"},
		{"japanese godo kaisha has its own mark", "Amazon Japan合同会社", "amazon-japan-gk"},
		{"a latin form is still dropped beside a japanese one", "株式会社Acme Inc.", "acme-kk"},
		{"the mark is written once when the form repeats", "株式会社Acme株式会社", "acme-kk"},
		// Mynavi writes full-width letters and the middle dot where hrmos and herp write
		// ASCII and a space; unidecode folds both, and the form test must not depend on which.
		{"full-width letters with a japanese form", "ＦＵＴＵＲＥＭＩＮＤ株式会社", "futuremind-kk"},
		{"full-width abbreviated form", "（株）ＡＢＣ", "abc-kk"},
		{"middle dot is a word break", "株式会社 Future・Mind", "future-mind-kk"},
		{"japanese form inside a name is kept", "Acme株式会社 東京支店", "acmezhu-shi-hui-she-dong-jing-zhi-dian"},
		{"a name that is only a japanese form is not erased", "株式会社", "zhu-shi-hui-she"},
		// The South-Asian private-company forms. "Pvt" is a form wherever it stands, but
		// "Private" and the bracketed "(P)" are forms only directly before a stripped "Limited"
		// or "Ltd": alone, "Private" is an ordinary word some employers' names end in.
		{"indian pvt ltd", "Acme Software Pvt Ltd", "acme-software"},
		{"indian pvt ltd, punctuated", "Acme Software Pvt. Ltd.", "acme-software"},
		{"indian pvt ltd, bracketed", "Acme Software (Pvt) Ltd", "acme-software"},
		{"bare pvt is a form on its own", "Zoho Corporation Pvt", "zoho"},
		{"indian private limited", "Acme Private Limited", "acme"},
		{"indian private ltd", "Acme Private Ltd.", "acme"},
		{"indian private limited, bracketed", "Acme (Private) Limited", "acme"},
		{"indian (p) ltd", "Infomaze Elite (P) Ltd.", "infomaze-elite"},
		{"singapore pte ltd", "EPAM Systems Pte. Ltd.", "epam-systems"},
		{"singapore pte ltd, bracketed", "Volvo Group Singapore (Pte.) Ltd.", "volvo-group-singapore"},
		// A dot is not a word break (it lives inside "B.V."), so these arrive as ONE word.
		{"forms glued by a dot", "Acme Pvt.Ltd.", "acme"},
		{"singapore forms glued by a dot", "Acme Pte.Ltd", "acme"},
		{"a dotted name is not a glued form", "Acme Foo.com", "acme-foo-com"},
		{"private alone is a word, not a form", "Julius Baer Private", "julius-baer-private"},
		{"private before a non-form is kept", "Private Bank", "private-bank"},
		{"private mid-name is kept", "Private Equity Partners", "private-equity-partners"},
		{"private before a non-limited form is kept", "Acme Private GmbH", "acme-private"},
		{"a bracketed initial alone is kept", "Milton Roy India (P)", "milton-roy-india-p"},
		{"a name that is only a compound form is not erased", "Private Limited", "private"},
		// The European and Latin-American forms (freehire#3876): each keyed its employer apart
		// from the same company's unsuffixed spelling — "Microsoft s.r.o.", "Accenture Kft.".
		{"balkan d.o.o.", "JYSK d.o.o.", "jysk"},
		{"croatian simple d.o.o.", "Simply Clean j.d.o.o.", "simply-clean"},
		{"balkan d.d.", "Hrvatski Telekom d.d.", "hrvatski-telekom"},
		{"czech s.r.o. after a comma", "Devoteam, s.r.o.", "devoteam"},
		{"hungarian kft", "Accenture Kft.", "accenture"},
		{"hungarian zrt", "Raiffeisen Bank Zrt.", "raiffeisen-bank"},
		{"hungarian nyrt", "OTP Bank Nyrt.", "otp-bank"},
		{"bulgarian eood", "Sunotec EOOD", "sunotec"},
		{"albanian sh.p.k.", "Acme sh.p.k.", "acme"},
		{"finnish oyj", "Elisa Oyj", "elisa"},
		{"norwegian asa", "Orkla ASA", "orkla"},
		{"lithuanian uab", "Reiz Tech UAB", "reiz-tech"},
		{"icelandic ehf", "Treble Technologies ehf.", "treble-technologies"},
		{"spanish s.l.", "Kapres Technology, S.L.", "kapres-technology"},
		{"brazilian ltda", "Accenture LTDA", "accenture"},
		{"portuguese lda", "Wondercom, Lda", "wondercom"},
		{"french sas", "Airbus S.A.S.", "airbus"},
		{"french sarl", "Emagine Consulting SARL", "emagine-consulting"},
		{"swiss sagl", "WellD Sagl", "welld"},
		{"belgian bvba", "Dataroots BVBA", "dataroots"},
		{"german ug", "Sorella UG", "sorella"},
		{"malaysian sdn bhd", "Acme Sdn Bhd", "acme"},
		{"malaysian bhd alone", "Mimos Bhd", "mimos"},
		{"sdn alone is not a form", "Acme Sdn", "acme-sdn"},
		// The Polish form is three words, and only the last is a form on its own.
		{"polish sp. z o.o.", "Antal Sp. z o.o.", "antal"},
		{"polish spółka z o.o.", "Mondi Spółka z o.o.", "mondi"},
		{"polish spz o.o.", "Acme Poland Sp.z o.o.", "acme-poland"},
		{"polish spolka, ascii", "Acme Spolka z o.o.", "acme"},
		{"polish o. o. spaced", "Grupa Allegro Sp. z o. o.", "grupa-allegro"},
		{"polish o. o. spaced, capitals", "KPS FOOD SP. Z O. O.", "kps-food"},
		{"polish o. o. spaced, bracketed", "Acme (Sp. z o. o.)", "acme"},
		{"polish o. o. with a no-break space", "Acme Sp. z o.\u00a0o.", "acme"},
		{"estonian oü, bracketed", "Acme (OÜ)", "acme"},
		// The South Slavic forms the letters-only comparison cannot carry: their bare letters
		// are words or other places' abbreviations, so they are matched as written.
		{"slovenian spaced d. o. o.", "Adria Mobil, d. o. o.", "adria-mobil"},
		{"slovenian spaced d. o. o., capitals", "GOODYEAR SLOVENIJA, D. O. O.", "goodyear-slovenija"},
		{"spaced d. o. o. before k.d.", "Bauhaus, d. o. o., k.d.", "bauhaus"},
		{"spaced d. o. o. mid-name is left to the slug", "Acme d. o. o. Ljubljana", "acme-d-o-o-ljubljana"},
		{"slovenian d.o.o. k.d.", "Lidl Slovenija d.o.o. k.d.", "lidl-slovenija"},
		{"croatian d.o.o. k.d.", "Lidl Hrvatska d.o.o. k.d.", "lidl-hrvatska"},
		{"serbian a.d.", "Banca Intesa a.d.", "banca-intesa"},
		{"serbian a.d., capitals", "Erste Bank A.D.", "erste-bank"},
		{"slovenian s.p.", "Prevozništvo Andrej Kraljič s.p.", "prevoznistvo-andrej-kraljic"},
		{"slovenian s.p. after a comma", "MEMAJA, Melita Dobnik, S.P.", "memaja-melita-dobnik"},
		{"slovenian d.n.o.", "Cikotić in partner, D.N.O.", "cikotic-in-partner"},
		{"slovenian cooperative z.o.o.", "KZ Sevnica z.o.o.", "kz-sevnica"},
		{"polish sp. z.o.o.", "Monsoon Sp. z.o.o.", "monsoon"},
		{"polish sp. zo.o.", "Graylight Imaging Sp. zo.o.", "graylight-imaging"},
		{"polish sp.zo.o. glued", "BIANCO LOGISTIC SP.ZO.O.", "bianco-logistic"},
		{"polish sp.z.o.o glued", "NoTiller sp.z.o.o", "notiller"},
		{"polish spółka zo.o.", "ALDI Spółka zo.o.", "aldi"},
		{"slovenian spaced d. d.", "Telekom Slovenije, d. d.", "telekom-slovenije"},
		{"croatian spaced d. d.", "Banka Intesa Sanpaolo d. d.", "banka-intesa-sanpaolo"},
		{"spaced d. d., capitals, no final dot", "PLODINE D. D", "plodine"},
		{"spaced d. d. after initials", "Actual I.T. d. d.", "actual-i-t"},
		{"spaced d. d. mid-name is left to the slug", "Acme d. d. Ljubljana", "acme-d-d-ljubljana"},
		// The registered seat a Slovenian or Croatian name carries after its form (freehire#3895).
		{"one-word name keeps its seat", "KRKA, d.d., Novo mesto", "krka-d-d-novo-mesto"},
		{"one-word name keeps its seat: scan", "SCAN, d.o.o., Preddvor", "scan-d-o-o-preddvor"},
		{"one-word name keeps its seat: bass", "Bass d.o.o., Celje", "bass-d-o-o-celje"},
		{"one-word name keeps its seat: spaced form", "ACME, d. o. o., Ljubljana", "acme-d-o-o-ljubljana"},
		{"a legal form is not a name word", "Housing Co., d.o.o., Ljubljana", "housing-co-d-o-o-ljubljana"},
		{"punctuation is not a name word", "SCAN / d.o.o., Preddvor", "scan-d-o-o-preddvor"},
		{"spaced d. d. before the seat", "Krka, tovarna zdravil, d. d., Novo mesto", "krka-tovarna-zdravil"},
		{"d.o.o. before the seat", "TERME KRKA, d.o.o., Novo mesto", "terme-krka"},
		{"spaced d. o. o. before the seat", "Adria Mobil, d. o. o., Novo mesto", "adria-mobil"},
		{"d.o.o. before a hyphenated seat", "Acme Group d.o.o., Ljubljana-Črnuče", "acme-group"},
		{"a seat with a digit is not a seat", "Acme d.o.o., Cesta 24", "acme-d-o-o-cesta-24"},
		{"a seat needs a form before it", "Acme, Novo mesto", "acme-novo-mesto"},
		{"a seat needs the dotted form", "Acme dd, Novo mesto", "acme-dd-novo-mesto"},
		// The Colombian public-utility form, after the S.A.S. or S.A. it qualifies.
		{"colombian s.a.s e.s.p.", "INTERASEO S.A.S E.S.P.", "interaseo"},
		{"colombian s.a e.s.p", "Conhydra S.A E.S.P", "conhydra"},
		{"colombian s.a.s. e.s.p.", "Empresas Públicas S.A.S. E.S.P.", "empresas-publicas"},
		// Their bare letters are not forms: a São Paulo store, a zoo, an advert, a meat
		// producer whose "ø" the letters-only comparison would drop.
		{"bare sp is são paulo, not a form", "Ragazzo Estacao Brooklin SP", "ragazzo-estacao-brooklin-sp"},
		{"bare ad is kept", "Garage Martin Despres AD", "garage-martin-despres-ad"},
		{"spaced a d is kept", "Associations Locales A D", "associations-locales-a-d"},
		{"italian s.p.a. is not s.p.", "Innovaway S.p.A.", "innovaway-s-p-a"},
		{"a zoo is still a zoo", "Fort Worth Zoo", "fort-worth-zoo"},
		{"bare sp zoo is not reached", "Play Company Sp zoo", "play-company-sp-zoo"},
		{"kød is not kd", "Bjerre Kød", "bjerre-kod"},
		{"a bare kd is a word, not k.d.", "NA-KD", "na-kd"},
		{"a bare kd is kept", "Lidl Srbija KD", "lidl-srbija-kd"},
		{"úřad is not ad", "Krajský úřad", "krajsky-urad"},
		{"cyrillic initials are not a.d.", "ИП Рыкалина А.Д.", "ip-rykalina-a-d"},
		{"cyrillic spaced initials are not d. d.", "ИП КИМ А. Д.", "ip-kim-a-d"},
		{"cyrillic spaced initials are kept", "ИП Москвин С. П.", "ip-moskvin-s-p"},
		{"cyrillic initials after a name", "ЗАВОД ИМЕНИ НЕМИРОВА А.Д.", "zavod-imeni-nemirova-a-d"},
		{"a&d is not d. d.", "Canopy A&D", "canopy-a-d"},
		{"s.m.a.d. is kept", "Acme S.M.A.D.", "acme-s-m-a-d"},
		// A bare ESP is Spain, or an acronym, never the form.
		{"bare esp is kept", "Millennium IT ESP", "millennium-it-esp"},
		{"bracketed esp is kept", "Hotmart (ESP)", "hotmart-esp"},
		{"a.s.p. is not e.s.p.", "A.S.P. Incorporated", "a-s-p"},
		// "Castel S.A.D" is a French home-care service (Service d'Aide à Domicile), not the
		// Iberian sports company the dotted S.A.D. also spells.
		{"s.a.d is kept", "CASTEL S.A.D", "castel-s-a-d"},
		{"estonian ou", "Shuttle99 OU", "shuttle99"},
		{"estonian oü", "Shuttle99 OÜ", "shuttle99"},
		{"a trailing z alone is kept", "Generation Z", "generation-z"},
		{"zoo is not the polish form", "Phoenix Zoo", "phoenix-zoo"},
		// German forms. startup.jobs and other aggregators write the register name, the
		// employer's own board the short one.
		{"german non-profit gmbh", "UnternehmerTUM gGmbH", "unternehmertum"},
		{"german non-profit gmbh written out", "AfB gemeinnützige GmbH", "afb"},
		{"german non-profit gmbh in ascii", "AfB gemeinnuetzige GmbH", "afb"},
		{"gemeinnuetzig alone is kept", "Gemeinnützige Wohnungsgesellschaft", "gemeinnutzige-wohnungsgesellschaft"},
		{"german written-out gmbh", "Hilscher Gesellschaft für Systemautomation mbH", "hilscher-gesellschaft-fur-systemautomation"},
		{"german kgaa compound", "MAIN5 GmbH & Co. KGaA", "main5"},
		{"german se kgaa compound", "Henkel AG & Co. KGaA", "henkel"},
		{"german ohg compound", "Computacenter AG & Co. oHG", "computacenter"},
		{"german civil partnership", "Weingut Spiess GbR", "weingut-spiess"},
		{"german registered association", "ADAC e.V.", "adac"},
		{"bare ev is kept", "Acme EV", "acme-ev"},
		{"german ug with its qualifier", "Acme UG (haftungsbeschränkt)", "acme"},
		{"german ug with its qualifier in ascii", "Acme UG (haftungsbeschraenkt)", "acme"},
		{"german cooperative", "Volksbank in Ostwestfalen eG", "volksbank-in-ostwestfalen"},
		{"capital eg is egypt, not the cooperative", "Orange EG", "orange-eg"},
		{"eg inside an acronym is kept", "Four Entertainment Group (4EG)", "four-entertainment-group-4eg"},
		{"empty stays empty", "", ""},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := CompanySlug(tc.in); got != tc.want {
				t.Errorf("CompanySlug(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}
