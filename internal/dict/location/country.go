package location

import "strings"

// alpha3ToAlpha2 maps the ISO 3166-1 alpha-3 code of every country on the region map
// (countryToRegion) to its alpha-2 equivalent, so a source stating alpha-3 (Ashby)
// normalizes like one using alpha-2 (Lever, Workday). It covers only that curated set,
// not all of ISO-3166: a code outside it resolves to nothing, as elsewhere here.
var alpha3ToAlpha2 = map[string]string{
	"deu": "de", "fra": "fr", "nld": "nl", "esp": "es", "swe": "se", "pol": "pl",
	"irl": "ie", "prt": "pt", "ita": "it", "bel": "be", "dnk": "dk", "fin": "fi",
	"aut": "at", "cze": "cz", "rou": "ro", "grc": "gr", "hun": "hu", "bgr": "bg",
	"hrv": "hr", "svk": "sk", "svn": "si", "ltu": "lt", "lva": "lv", "est": "ee",
	"lux": "lu", "che": "ch", "nor": "no", "ukr": "ua", "isl": "is",
	"srb": "rs", "bih": "ba", "mkd": "mk", "alb": "al", "mne": "me", "xkx": "xk",
	"cyp": "cy", "mlt": "mt", "lie": "li", "mco": "mc", "and": "ad", "smr": "sm",
	"gbr": "gb",
	"usa": "us", "can": "ca",
	"arg": "ar", "bra": "br", "mex": "mx", "chl": "cl", "col": "co", "per": "pe",
	"ury": "uy", "ecu": "ec", "bol": "bo", "pry": "py", "ven": "ve", "cri": "cr",
	"pan": "pa", "gtm": "gt", "dom": "do", "hnd": "hn", "slv": "sv", "nic": "ni",
	"pri": "pr",
	"sgp": "sg", "jpn": "jp", "aus": "au", "nzl": "nz", "ind": "in", "hkg": "hk",
	"twn": "tw", "kor": "kr", "chn": "cn", "mys": "my", "tha": "th", "phl": "ph",
	"vnm": "vn", "idn": "id", "bgd": "bd", "pak": "pk", "lka": "lk", "npl": "np",
	"khm": "kh", "lao": "la", "mmr": "mm", "mng": "mn", "brn": "bn", "mac": "mo",
	"are": "ae", "sau": "sa", "isr": "il", "egy": "eg", "tur": "tr", "qat": "qa",
	"kwt": "kw", "bhr": "bh", "omn": "om", "jor": "jo", "lbn": "lb", "irq": "iq",
	"irn": "ir", "mar": "ma", "dza": "dz", "tun": "tn", "lby": "ly", "yem": "ye",
	"pse": "ps",
	"zaf": "za", "nga": "ng", "ken": "ke", "gha": "gh", "eth": "et", "tza": "tz",
	"uga": "ug", "rwa": "rw", "sen": "sn", "civ": "ci", "cmr": "cm", "ago": "ao",
	"moz": "mz", "zmb": "zm", "zwe": "zw", "mus": "mu",
	"rus": "ru", "blr": "by", "mda": "md", "arm": "am", "aze": "az", "geo": "ge",
	"uzb": "uz", "kaz": "kz", "kgz": "kg", "tjk": "tj", "tkm": "tm",
	"mtq": "mq", "glp": "gp", "guf": "gf", "reu": "re", "pyf": "pf",
	// The nameOnlyCountries.
	"atg": "ag", "aia": "ai", "abw": "aw", "brb": "bb", "blm": "bl", "bes": "bq", "bhs": "bs",
	"blz": "bz", "cub": "cu", "cuw": "cw", "dma": "dm", "flk": "fk", "grd": "gd", "guy": "gy",
	"hti": "ht", "jam": "jm", "kna": "kn", "cym": "ky", "lca": "lc", "maf": "mf", "msr": "ms",
	"sur": "sr", "sxm": "sx", "tca": "tc", "tto": "tt", "vct": "vc", "vgb": "vg", "vir": "vi",
	"bmu": "bm", "grl": "gl", "spm": "pm",
	"bfa": "bf", "bdi": "bi", "ben": "bj", "bwa": "bw", "cod": "cd", "caf": "cf", "cog": "cg",
	"cpv": "cv", "dji": "dj", "eri": "er", "gab": "ga", "gmb": "gm", "gin": "gn", "gnq": "gq",
	"gnb": "gw", "com": "km", "lbr": "lr", "lso": "ls", "mdg": "mg", "mli": "ml", "mrt": "mr",
	"mwi": "mw", "nam": "na", "ner": "ne", "syc": "sc", "sdn": "sd", "shn": "sh", "sle": "sl",
	"som": "so", "ssd": "ss", "stp": "st", "swz": "sz", "tcd": "td", "tgo": "tg", "myt": "yt",
	"afg": "af", "asm": "as", "btn": "bt", "cck": "cc", "cok": "ck", "cxr": "cx", "fji": "fj",
	"fsm": "fm", "gum": "gu", "kir": "ki", "mhl": "mh", "mnp": "mp", "mdv": "mv", "ncl": "nc",
	"nfk": "nf", "nru": "nr", "niu": "nu", "png": "pg", "plw": "pw", "slb": "sb", "tkl": "tk",
	"tls": "tl", "ton": "to", "tuv": "tv", "vut": "vu", "wlf": "wf", "wsm": "ws",
	"syr": "sy",
	"ala": "ax", "fro": "fo", "gib": "gi", "vat": "va",
	"ggy": "gg", "imn": "im", "jey": "je",
}

// CountryCode maps a country, written as alpha-2, alpha-3 or a plain name, to freehire's
// canonical lowercase alpha-2 code, and a value outside the curated set (countryToRegion)
// to "". It is for a value that is a country for certain: a person's choice in a form, a
// stored code, the country field of a search. The name case reuses nameToCountry, the
// lookup Parse uses for a location string's country token.
func CountryCode(value string) string {
	c := strings.ToLower(strings.TrimSpace(value))
	if _, ok := countryToRegion[c]; ok {
		return c
	}
	if a2, ok := alpha3ToAlpha2[c]; ok {
		return a2
	}
	return nameToCountry[c]
}

// NormalizeCountry is CountryCode for the country an ATS supplies. The field's format varies
// by ATS and even by employer: alpha-2 (Lever, Workday), alpha-3 ("USA", Ashby) or a plain
// name ("United States", Ashby). A value it returns "" for leaves the country for the
// location/description dictionaries to fill.
//
// Such a field holds other things too. "NA" is "not applicable", and a US state or Canadian
// province stands where a country belongs (schema.org's applicantLocationRequirements, a
// "City, ST" pair). So "NA" and the nameOnlyCountries codes that are also a state's ("GA",
// "NC") name no country here; Gabon comes by name and as "GAB".
func NormalizeCountry(code string) string {
	c := strings.ToLower(strings.TrimSpace(code))
	if c == "na" || isNameOnlyCode(c) && isSubdivisionName(c) {
		return ""
	}
	return CountryCode(c)
}
