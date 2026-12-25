package location

// nameOnlyCountries groups, under the region codes of regionCountries, the countries a
// location line states by NAME and never by a bare ISO code. Each of these codes is
// something else far more often: "NC" stands in 120,000 open postings and is North
// Carolina, not New Caledonia; "GA", "SC", "VA" and "KY" are states too, "MH" is
// Maharashtra, "BS" and "SO" are Swiss cantons, "BW" and "SH" German Länder.
//
// Such a code counts only right after a place of its own country (codeAfterItsPlace), in a
// country field unless it is also a state's (NormalizeCountry), and where a person picked it
// or freehire stored it (CountryCode).
//
// Left out: North Korea (the lines naming it are South Korean towns under a mistyped
// country), Western Sahara (assigning it is not a dictionary decision), Svalbard (part of
// Norway), Pitcairn, the British Indian Ocean Territory and the uninhabited territories.
var nameOnlyCountries = map[string][]string{
	"latam": {
		"bz", "cu", "gy", "ht", "jm", "sr", "fk",
		// The rest of the Caribbean.
		"ag", "ai", "aw", "bb", "bl", "bq", "bs", "cw", "dm", "gd", "kn", "ky", "lc", "mf",
		"ms", "sx", "tc", "tt", "vc", "vg", "vi",
	},
	"north_america": {"bm", "gl", "pm"},
	"africa": {
		"bf", "bi", "bj", "bw", "cd", "cf", "cg", "cv", "dj", "er", "ga", "gm", "gn", "gq",
		"gw", "km", "lr", "ls", "mg", "ml", "mr", "mw", "na", "ne", "sc", "sd", "sh", "sl",
		"so", "ss", "st", "sz", "td", "tg", "yt",
	},
	"apac": {
		"af", "bt", "mv", "tl",
		// Oceania.
		"as", "cc", "ck", "cx", "fj", "fm", "gu", "ki", "mh", "mp", "nc", "nf", "nr", "nu",
		"pg", "pw", "sb", "tk", "to", "tv", "vu", "wf", "ws",
	},
	"mena": {"sy"},
	"eu":   {"ax", "fo", "gi", "va"},
	// The Crown dependencies are outside the United Kingdom and inside its job market.
	"uk": {"gg", "im", "je"},
}

// nameOnlyCountryNames resolves the names of nameOnlyCountries, in the spellings the
// catalogue writes. Merged into nameToCountry at init.
//
// Withheld, because the name is another place far more often: "granada" (Spain),
// "grenade" (a French town), "norfolk" (Virginia), "trinidad" (Colorado), "antigua"
// (Fuerteventura), "saint martin" and its spellings, "saint helena" (California), "saint
// vincent", "st lucia" (a suburb of Brisbane), "vatican" (Louisiana), "aland" (India,
// Germany). Withheld as undecided: "virgin islands", which are British or American, and
// "congo" with "republic of the congo", beside which most lines name a city of the
// Democratic Republic.
var nameOnlyCountryNames = map[string]string{
	// Latin America and the Caribbean.
	"antigua and barbuda": "ag", "antigua & barbuda": "ag", "anguilla": "ai", "aruba": "aw",
	"barbados": "bb", "saint barthélemy": "bl", "saint-barthélemy": "bl",
	"saint barthelemy": "bl", "bonaire": "bq", "caribbean netherlands": "bq",
	"bahamas": "bs", "the bahamas": "bs", "belize": "bz", "belice": "bz", "cuba": "cu",
	"curaçao": "cw", "curacao": "cw", "dominica": "dm", "falkland islands": "fk",
	"islas malvinas": "fk", "grenada": "gd", "guyana": "gy", "haiti": "ht", "haití": "ht",
	"jamaica": "jm", "saint kitts and nevis": "kn", "st. kitts and nevis": "kn",
	"st kitts and nevis": "kn", "saint kitts": "kn", "cayman islands": "ky",
	"grand cayman": "ky", "saint lucia": "lc", "st. lucia": "lc",
	"collectivité de saint-martin": "mf", "montserrat": "ms", "suriname": "sr",
	"sint maarten": "sx", "sint-maarten": "sx", "st. maarten": "sx", "st maarten": "sx",
	"turks and caicos islands": "tc", "turks and caicos": "tc", "turks & caicos": "tc",
	"trinidad and tobago": "tt", "trinidad & tobago": "tt", "trinidad y tobago": "tt",
	"saint vincent and the grenadines": "vc", "st. vincent and the grenadines": "vc",
	"st vincent and the grenadines": "vc", "british virgin islands": "vg", "bvi": "vg",
	"us virgin islands": "vi", "u.s. virgin islands": "vi", "usvi": "vi",
	// North America.
	"bermuda": "bm", "greenland": "gl", "grønland": "gl", "grönland": "gl",
	"saint pierre and miquelon": "pm", "saint-pierre-et-miquelon": "pm",
	// Africa.
	"burkina faso": "bf", "буркина-фасо": "bf", "burundi": "bi", "benin": "bj",
	"bénin": "bj", "botswana": "bw", "democratic republic of the congo": "cd",
	"democratic republic of congo": "cd", "dr congo": "cd", "drc": "cd",
	// "Congo, The Democratic Republic of the", the inverted ISO name.
	"the democratic republic of the": "cd", "democratic republic of the": "cd",
	"central african republic": "cf", "république centrafricaine": "cf",
	"congo-brazzaville": "cg", "cabo verde": "cv", "cape verde": "cv", "djibouti": "dj",
	"eritrea": "er", "gabon": "ga", "gambia": "gm", "the gambia": "gm", "guinea": "gn",
	"guinée": "gn", "гвинея": "gn", "equatorial guinea": "gq", "guinea-bissau": "gw",
	"guinea bissau": "gw", "comoros": "km", "comores": "km", "liberia": "lr",
	"libéria": "lr", "lesotho": "ls", "madagascar": "mg", "mali": "ml", "mauritania": "mr",
	"mauritanie": "mr", "malawi": "mw", "namibia": "na", "niger": "ne", "seychelles": "sc",
	"sudan": "sd", "ascension island": "sh", "sierra leone": "sl", "somalia": "so",
	"south sudan": "ss", "sao tome and principe": "st", "são tomé and príncipe": "st",
	"eswatini": "sz", "swaziland": "sz", "chad": "td", "tchad": "td", "togo": "tg",
	"mayotte": "yt",
	// Asia and the Pacific.
	"afghanistan": "af", "american samoa": "as", "amerikanisch-samoa": "as", "bhutan": "bt",
	"cocos islands": "cc", "cook islands": "ck", "christmas island": "cx", "fiji": "fj",
	"micronesia": "fm", "federated states of micronesia": "fm", "guam": "gu",
	"kiribati": "ki", "marshall islands": "mh", "northern mariana islands": "mp",
	"saipan": "mp", "maldives": "mv", "new caledonia": "nc", "nouvelle-calédonie": "nc",
	"nouvelle calédonie": "nc", "norfolk island": "nf", "nauru": "nr", "niue": "nu",
	"papua new guinea": "pg", "palau": "pw", "solomon islands": "sb", "tokelau": "tk",
	"timor-leste": "tl", "timor leste": "tl", "east timor": "tl", "tonga": "to",
	"tuvalu": "tv", "vanuatu": "vu", "wallis and futuna": "wf", "samoa": "ws",
	// The Middle East.
	"syria": "sy", "syrian arab republic": "sy", "сирия": "sy",
	// Europe.
	"åland islands": "ax", "åland": "ax", "ahvenanmaa": "ax", "faroe islands": "fo",
	"færøerne": "fo", "gibraltar": "gi",
	"vatican city": "va", "holy see": "va", "guernsey": "gg", "isle of man": "im",
	"jersey": "je",
}

// isNameOnlyCode reports whether code is the ISO code of a nameOnlyCountries country.
func isNameOnlyCode(code string) bool {
	_, ok := countryToRegion[code]
	return ok && !isBareCode(code)
}

// codeAfterItsPlace reports whether code, a nameOnlyCountries code, stands right after a
// place of its own country, or after the country's own name: "Kingston, JM", "Libreville,
// GA", "Gabon, GA". A code that is also a US state or a Canadian province needs the
// dictionary's FIRST reading of the place to be the country; for any other one a namesake
// there is enough ("Hamilton, BM", though Hamilton is first the Canadian city).
func codeAfterItsPlace(code, place string) bool {
	if !isNameOnlyCode(code) {
		return false
	}
	if isRecognizedCityOf(place, code) {
		return true
	}
	return !isSubdivisionName(code) && (hasPlaceIn(place, code) || contestedCityIn(place, code) != "")
}

// countryNamesakes are the places called like a nameOnlyCountries country that the town
// tables lack, by the country they lie in: the Nigerian state of Niger, Bonaire in Georgia,
// the Valencian Montserrat, Tonga in Mpumalanga.
var countryNamesakes = map[string]string{
	"niger": "ng", "bonaire": "us", "montserrat": "es", "tonga": "za",
}

// townNamedLikeCountry reports whether tok, the name of a nameOnlyCountries country standing
// at toks[i], is a town of the same name in another country: the rest of its location names
// that country and no other. "Jamaica, US" is in Queens, "Liberia, Guanacaste, Costa Rica" in
// Costa Rica; "Kingston, Jamaica" and a list of several countries keep the country. A
// location that names nothing else is read by the caller's countries.
func (p *parseState) townNamedLikeCountry(i int, tok string) bool {
	if !isNameOnlyCode(nameToCountry[tok]) {
		return false
	}
	if p.beside.isTown == nil || p.beside.loc != p.segs[i] {
		p.beside = p.namesIn(i)
	}
	town, asked := p.beside.isTown[tok]
	if !asked {
		town = isTownBeside(tok, p.beside.places, p.hint)
		p.beside.isTown[tok] = town
	}
	return town
}

// locationNames is what townNamedLikeCountry has read of one location: a line may repeat a
// country name thousands of times.
type locationNames struct {
	loc    tokenLocation
	places map[string]struct{} // every place the location names
	isTown map[string]bool     // the answers given, by country name
}

// namesIn collects the places of the location toks[i] belongs to.
func (p *parseState) namesIn(i int) locationNames {
	names := locationNames{loc: p.segs[i], places: map[string]struct{}{}, isTown: map[string]bool{}}
	first := i
	for first > 0 && p.segs[first-1] == names.loc {
		first--
	}
	for j := first; j < len(p.toks) && p.segs[j] == names.loc; j++ {
		names.places[cutPlaceWords(cutPlacePrefix(trimToken(p.toks[j])))] = struct{}{}
	}
	return names
}

// isTownBeside is townNamedLikeCountry's rule: tok, a country's name, beside the places of
// its location. The caller's countries (known) speak only where the location is silent.
func isTownBeside(tok string, places, known map[string]struct{}) bool {
	// A country, a subdivision or a curated city outranks a name only the city table knows:
	// "Edo" beside "Nigeria" is the state, though alone it reads as Tokyo.
	stated, inferred := map[string]struct{}{}, map[string]struct{}{}
	for place := range places {
		if place == tok {
			// The name written twice proves nothing: "Jamaica - Jamaica, NY 11418".
			continue
		}
		if c := statedBeside(place, tok); c != "" {
			stated[c] = struct{}{}
		} else if ce, ok := cityDict[place]; ok && !ce.Contested {
			inferred[ce.Country] = struct{}{}
		}
	}
	own := nameToCountry[tok]
	if _, ok := inferred[own]; ok {
		return false
	}
	others := stated
	if len(others) == 0 {
		others = inferred
	}
	if len(others) == 0 {
		others = known
	}
	if len(others) != 1 {
		return false
	}
	for country := range others {
		return country != own && hasTownCalled(tok, country)
	}
	return false
}

// statedBeside is the country tok states in a location that also names town: a country, a
// curated city, a subdivision or a bare code; "" for anything else. "Georgia" is the state:
// no namesake of these countries lies in the country of Georgia.
func statedBeside(tok, town string) string {
	if c, ok := nameToCountry[tok]; ok {
		return c
	}
	if c := StateCountry(tok); c != "" {
		return c
	}
	if c, ok := resolveSubdivision(tok, town); ok {
		return c
	}
	// Any other code speaks beside its own country's name only: "Liberia, LR".
	if isBareCode(tok) || tok == nameToCountry[town] {
		return tok
	}
	return ""
}

// stateOfNamesake returns the country of state, a US state or a Canadian province, when it
// has a town called like name, a nameOnlyCountries country: "ny" and "jamaica".
func stateOfNamesake(state, name string) (string, bool) {
	owner, ok := subdivisionToCountry[state]
	return owner, ok && isNameOnlyCode(nameToCountry[name]) && hasTownCalled(name, owner)
}

// hasTownCalled reports whether country has a town called name, whatever else the name is
// first: hasPlaceIn asks nameToCountry before the city tables, and here that is the very
// reading in question.
func hasTownCalled(name, country string) bool {
	if countryNamesakes[name] == country || cityDict[name].Country == country {
		return true
	}
	if contestedCityIn(name, country) != "" {
		return true
	}
	_, ok := smallPlaceCandidates(name)[country]
	return ok
}

func init() {
	for name, country := range nameOnlyCountryNames {
		if existing, dup := nameToCountry[name]; dup {
			panic("location: nameOnlyCountryNames[" + name + "] is already in nameToCountry as " + existing)
		}
		nameToCountry[name] = country
	}
}
