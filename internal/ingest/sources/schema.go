package sources

import (
	"bytes"
	"math"
	"slices"
	"strings"

	"github.com/strelov1/freehire/internal/platform/json"
)

// Shared schema.org JobPosting decode helpers. ATS boards that server-render (or inline) a
// schema.org JobPosting ld+json block share the same field shapes; these types and mappers let
// each adapter decode the common parts without redeclaring them.

// IsTelecommute reports whether a schema.org JobPosting's jobLocationType states a fully
// remote role: the enum is TELECOMMUTE, compared without regard to case or surrounding space,
// since some boards write it in lower case.
func IsTelecommute(jobLocationType string) bool {
	return strings.EqualFold(strings.TrimSpace(jobLocationType), "TELECOMMUTE")
}

// oneOrMany decodes a schema.org field the site writes as either one value or an array of
// them — employmentType ("FULL_TIME" or ["FULL_TIME","TEMPORARY"]), jobLocation,
// applicantLocationRequirements. It dispatches on the leading byte and reports a body that is
// neither, rather than trying one shape and falling back with the error dropped: that reads
// ["US"] as one empty Place. null is "nothing stated" and decodes to one zero value.
func oneOrMany[T any](raw json.RawMessage) ([]T, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) > 0 && raw[0] == '[' {
		var many []T
		if err := json.Unmarshal(raw, &many); err != nil {
			return nil, err
		}
		return many, nil
	}
	var one T
	if err := json.Unmarshal(raw, &one); err != nil {
		return nil, err
	}
	return []T{one}, nil
}

// schemaEmploymentType maps a schema.org JobPosting employmentType enum onto the freehire
// vocabulary, returning "" for an unknown/absent value (e.g. "OTHER") so the description parser
// decides. Shared by the ld+json adapters (northstone, briefhq, djinni, talentlyft,
// onstrider).
func schemaEmploymentType(t string) string {
	// "Full Time" (remotejobsfinder) reads as FULL_TIME.
	switch strings.ReplaceAll(strings.ToUpper(strings.TrimSpace(t)), " ", "_") {
	case "FULL_TIME":
		return "full_time"
	case "PART_TIME":
		return "part_time"
	case "CONTRACTOR", "TEMPORARY":
		return "contract"
	case "INTERN", "INTERNSHIP":
		return "internship"
	default:
		return ""
	}
}

// schemaFirstEmploymentType reads a single enum or the first enum of a list for callers that store one type.
func schemaFirstEmploymentType(raw json.RawMessage) string {
	types, err := oneOrMany[string](raw)
	if err != nil || len(types) == 0 {
		return ""
	}
	return types[0]
}

// schemaFixedTermEmploymentType reads employmentType, a string or a list, for boards whose
// TEMPORARY is a fixed-term EMPLOYMENT (a French CDD, a Swiss "befristet" post) rather than
// contract work, so it states nothing on its own; the first value that does decide wins.
// Shared by taleez, dualoo and refline.
func schemaFixedTermEmploymentType(raw json.RawMessage) string {
	types, err := oneOrMany[string](raw)
	if err != nil {
		return ""
	}
	for _, t := range types {
		if strings.EqualFold(strings.TrimSpace(t), "TEMPORARY") {
			continue
		}
		if et := schemaEmploymentType(t); et != "" {
			return et
		}
	}
	return ""
}

// schemaScheduleType maps an employmentType that may be a string or a list, for the Dutch public
// boards whose TEMPORARY is NOT contract work: a government or university appointment starts as a
// fixed-term contract, so most of their postings state TEMPORARY (werkenvoornederland,
// academictransfer). Only an internship and a single
// full- or part-time schedule are stated losslessly; anything else yields "".
func schemaScheduleType(v any) string {
	var types []string
	switch t := v.(type) {
	case string:
		types = []string{t}
	case []any:
		for _, e := range t {
			if s, ok := e.(string); ok {
				types = append(types, s)
			}
		}
	}
	for _, t := range types {
		if t == "INTERN" || t == "INTERNSHIP" {
			return "internship"
		}
	}
	if len(types) == 1 && (types[0] == "FULL_TIME" || types[0] == "PART_TIME") {
		return schemaEmploymentType(types[0])
	}
	return ""
}

// schemaSalaryPeriods maps a schema.org QuantitativeValue unitText onto the freehire salary
// period vocabulary. WEEK has no counterpart there and yields "".
var schemaSalaryPeriods = map[string]string{
	"HOUR":  "hour",
	"DAY":   "day",
	"MONTH": "month",
	"YEAR":  "year",
}

// schemaSalaryPeriod maps a JobPosting baseSalary's unitText onto the freehire vocabulary,
// returning "" for an absent or unmapped unit.
func schemaSalaryPeriod(unit string) string {
	return schemaSalaryPeriods[strings.ToUpper(strings.TrimSpace(unit))]
}

// schemaAddress is a schema.org PostalAddress as ATS JobPosting ld+json emits it. The ld+json
// adapters decode jobLocation.address into it instead of each redeclaring the same three fields.
type schemaAddress struct {
	AddressLocality string `json:"addressLocality"`
	AddressRegion   string `json:"addressRegion"`
	AddressCountry  string `json:"addressCountry"`
}

// Location joins the address parts as "City, Region, Country", skipping blanks. Adapters whose
// jobLocation carries all three parts use it instead of re-spelling the joinNonEmpty. A board
// that intentionally omits the region (to avoid it surfacing in the text) must NOT use this.
func (a schemaAddress) Location() string {
	return joinNonEmpty(a.AddressLocality, a.AddressRegion, a.AddressCountry)
}

// schemaPlace is one schema.org Place (a jobLocation entry): its postal address.
type schemaPlace struct {
	Address schemaAddress `json:"address"`
}

// schemaPlaces decodes JobPosting.jobLocation, which ATS ld+json emits as EITHER a single Place
// object OR an array of them, normalizing both to a slice. Without this a single-object
// jobLocation fails to unmarshal into a []schemaPlace and the whole posting is silently
// dropped.
type schemaPlaces []schemaPlace

func (p *schemaPlaces) UnmarshalJSON(b []byte) error {
	places, err := oneOrMany[schemaPlace](b)
	if err != nil {
		return err
	}
	*p = places
	return nil
}

// schemaPlacesLocation renders a JobPosting's places as "Locality, Region" entries joined by
// "; ", with the countries their addresses state. Shared by dualoo and refline.
func schemaPlacesLocation(places schemaPlaces) (string, []string) {
	var locs, countries []string
	for _, pl := range places {
		if loc := joinNonEmpty(pl.Address.AddressLocality, pl.Address.AddressRegion); loc != "" && !slices.Contains(locs, loc) {
			locs = append(locs, loc)
		}
		for _, c := range countryFromCode(pl.Address.AddressCountry) {
			if !slices.Contains(countries, c) {
				countries = append(countries, c)
			}
		}
	}
	return strings.Join(locs, "; "), countries
}

// schemaNamedArea is one schema.org node that carries just a name — a Country, AdministrativeArea,
// or City entry in a JobPosting's applicantLocationRequirements. ATS ld+json only ever needs the
// name out of it.
type schemaNamedArea struct {
	Name string `json:"name"`
}

// schemaNamedAreas decodes JobPosting.applicantLocationRequirements the same way schemaPlaces
// decodes jobLocation: the schema.org spec allows EITHER a single node (one country a fully-
// remote posting is open to) OR an array of them (several), and json.Unmarshal of an array into
// a bare-object field returns an error from the TOP-LEVEL call even though every other field
// decoded. A caller that treats that as "no usable JobPosting" (as ldJobPosting's callers do)
// would drop the WHOLE posting over one field's shape. Shared by any ld+json adapter reading
// this field.
type schemaNamedAreas []schemaNamedArea

func (a *schemaNamedAreas) UnmarshalJSON(b []byte) error {
	areas, err := oneOrMany[schemaNamedArea](b)
	if err != nil {
		return err
	}
	*a = areas
	return nil
}

// Names returns every area's name, in order — the only field an adapter needs out of this type.
func (a schemaNamedAreas) Names() []string {
	names := make([]string, 0, len(a))
	for _, n := range a {
		names = append(names, n.Name)
	}
	return names
}

// schemaMonetaryAmount is a JobPosting baseSalary whose figures are JSON numbers: one value, or a
// minValue/maxValue pair, per unitText.
type schemaMonetaryAmount struct {
	Currency string `json:"currency"`
	Value    struct {
		Value    float64 `json:"value"`
		MinValue float64 `json:"minValue"`
		MaxValue float64 `json:"maxValue"`
		UnitText string  `json:"unitText"`
	} `json:"value"`
}

// apply sets the job's salary when the amount is in currency and names a period the vocabulary
// knows. A lone value is both ends of the range.
func (a *schemaMonetaryAmount) apply(j *Job, currency string) {
	if a == nil || !strings.EqualFold(strings.TrimSpace(a.Currency), currency) {
		return
	}
	period := schemaSalaryPeriod(a.Value.UnitText)
	lo, hi := roundedAmount(a.Value.MinValue, a.Value.Value), roundedAmount(a.Value.MaxValue, a.Value.Value)
	if period == "" || (lo == nil && hi == nil) {
		return
	}
	j.SalaryMin, j.SalaryMax, j.SalaryCurrency, j.SalaryPeriod = lo, hi, currency, period
}

// roundedAmount rounds the first positive figure, or nil when none is.
func roundedAmount(vals ...float64) *int {
	for _, v := range vals {
		if v > 0 {
			r := int(math.Round(v))
			return &r
		}
	}
	return nil
}
