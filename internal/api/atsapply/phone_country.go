package atsapply

// phoneCountrySpec is how one country's mobile numbers are written: its ITU calling code, the
// lengths a mobile number has once the country code is dropped, and the trunk digit a domestic
// number carries in front ("" when the country has none).
type phoneCountrySpec struct {
	callingCode int
	national    []int
	trunk       string
}

// phoneCountry covers only the countries internal/dict/location resolves, read off
// libphonenumber's
// PhoneNumberMetadata.xml (countryCode, mobile possibleLengths, nationalPrefix), so the phone
// rule can never infer a country the profile's location could not have named.
var phoneCountry = map[string]phoneCountrySpec{
	"ad": {376, []int{6, 9}, ""}, "ae": {971, []int{9}, "0"},
	"al": {355, []int{9}, "0"}, "am": {374, []int{8}, "0"},
	"ao": {244, []int{9}, ""}, "ar": {54, []int{10, 11}, "0"},
	"at": {43, []int{7, 8, 9, 10, 11, 12, 13}, "0"},
	"au": {61, []int{9}, "0"}, "az": {994, []int{9}, "0"},
	"ba": {387, []int{8, 9}, "0"}, "bd": {880, []int{10}, "0"},
	"be": {32, []int{9}, "0"}, "bg": {359, []int{8, 9}, "0"},
	"bh": {973, []int{8}, ""}, "bn": {673, []int{7}, ""},
	"bo": {591, []int{8}, "0"}, "br": {55, []int{10, 11}, "0"},
	"by": {375, []int{9}, ""}, "ca": {1, []int{10}, ""},
	"ch": {41, []int{9}, "0"}, "ci": {225, []int{10}, ""},
	"cl": {56, []int{9}, ""}, "cm": {237, []int{9}, ""},
	"cn": {86, []int{11}, "0"}, "co": {57, []int{10}, "0"},
	"cr": {506, []int{8}, ""}, "cy": {357, []int{8}, ""},
	"cz": {420, []int{9}, ""}, "de": {49, []int{10, 11}, "0"},
	"dk": {45, []int{8}, ""}, "do": {1, []int{10}, ""},
	"dz": {213, []int{9}, "0"}, "ec": {593, []int{9}, "0"},
	"ee": {372, []int{7, 8}, ""}, "eg": {20, []int{10}, "0"},
	"es": {34, []int{9}, ""}, "et": {251, []int{9}, "0"},
	"fi": {358, []int{6, 7, 8, 9, 10}, "0"}, "fr": {33, []int{9}, "0"},
	"gb": {44, []int{10}, "0"}, "ge": {995, []int{9}, "0"},
	"gh": {233, []int{9}, "0"}, "gr": {30, []int{10}, ""},
	"gt": {502, []int{8}, ""}, "hk": {852, []int{8}, ""},
	"hn": {504, []int{8}, ""}, "hr": {385, []int{8, 9}, "0"},
	"hu": {36, []int{9}, ""}, "id": {62, []int{9, 10, 11, 12}, "0"},
	"ie": {353, []int{9}, "0"}, "il": {972, []int{9}, "0"},
	"in": {91, []int{10}, "0"}, "iq": {964, []int{10}, "0"},
	"ir": {98, []int{10}, "0"}, "is": {354, []int{7, 9}, ""},
	"it": {39, []int{9, 10}, ""}, "jo": {962, []int{9}, "0"},
	"jp": {81, []int{10}, "0"}, "ke": {254, []int{9}, "0"},
	"kg": {996, []int{9}, "0"}, "kh": {855, []int{8, 9}, "0"},
	"kr": {82, []int{9, 10}, "0"}, "kw": {965, []int{8}, ""},
	"kz": {7, []int{10}, ""}, "la": {856, []int{9, 10}, "0"},
	"lb": {961, []int{7, 8}, "0"}, "li": {423, []int{7, 9}, "0"},
	"lk": {94, []int{9}, "0"}, "lt": {370, []int{8}, "0"},
	"lu": {352, []int{9}, ""}, "lv": {371, []int{8}, ""},
	"ly": {218, []int{9}, "0"}, "ma": {212, []int{9}, "0"},
	"mc": {377, []int{8, 9}, "0"}, "md": {373, []int{8}, "0"},
	"me": {382, []int{8}, "0"}, "mk": {389, []int{8}, "0"},
	"mm": {95, []int{7, 8, 9, 10}, "0"}, "mn": {976, []int{8}, "0"},
	"mo": {853, []int{8}, ""}, "mt": {356, []int{8}, ""},
	"mu": {230, []int{8}, ""}, "mx": {52, []int{10}, ""},
	"my": {60, []int{9, 10}, "0"}, "mz": {258, []int{9}, ""},
	"ng": {234, []int{10}, "0"}, "ni": {505, []int{8}, ""},
	"nl": {31, []int{9, 11}, "0"}, "no": {47, []int{8}, ""},
	"np": {977, []int{10}, "0"}, "nz": {64, []int{8, 9, 10}, "0"},
	"om": {968, []int{8}, ""}, "pa": {507, []int{7, 8}, ""},
	"pe": {51, []int{9}, "0"}, "ph": {63, []int{10}, "0"},
	"pk": {92, []int{10}, "0"}, "pl": {48, []int{9}, ""},
	"pr": {1, []int{10}, ""}, "ps": {970, []int{9}, "0"},
	"pt": {351, []int{9}, ""}, "py": {595, []int{9}, "0"},
	"qa": {974, []int{8}, ""}, "ro": {40, []int{9}, "0"},
	"rs": {381, []int{8, 9, 10}, "0"}, "ru": {7, []int{10}, ""},
	"rw": {250, []int{9}, "0"}, "sa": {966, []int{9}, "0"},
	"se": {46, []int{9}, "0"}, "sg": {65, []int{8}, ""},
	"si": {386, []int{8}, "0"}, "sk": {421, []int{9}, "0"},
	"sm": {378, []int{8}, ""}, "sn": {221, []int{9}, ""},
	"sv": {503, []int{8}, ""}, "th": {66, []int{9}, "0"},
	"tj": {992, []int{9}, ""}, "tm": {993, []int{8}, ""},
	"tn": {216, []int{8}, ""}, "tr": {90, []int{10}, "0"},
	"tw": {886, []int{9}, "0"}, "tz": {255, []int{9}, "0"},
	"ua": {380, []int{9}, "0"}, "ug": {256, []int{9}, "0"},
	"us": {1, []int{10}, ""}, "uy": {598, []int{8}, "0"},
	"uz": {998, []int{9}, ""}, "ve": {58, []int{10}, "0"},
	"vn": {84, []int{9}, "0"}, "xk": {383, []int{8}, "0"},
	"ye": {967, []int{9}, "0"}, "za": {27, []int{5, 6, 7, 8, 9}, "0"},
	"zm": {260, []int{9}, "0"}, "zw": {263, []int{9}, "0"},
}
