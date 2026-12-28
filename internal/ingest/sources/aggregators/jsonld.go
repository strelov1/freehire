package aggregators

import (
	"bytes"
	"html"
	"strings"
	"time"

	"github.com/strelov1/freehire/internal/ingest/sources/kit"
	"github.com/strelov1/freehire/internal/platform/json"
)

// ldPosting is the common part of a schema.org JobPosting these adapters read. Shapes that a
// board writes as one value or an array (jobLocation, applicantLocationRequirements,
// employmentType) are decoded tolerantly below; baseSalary stays raw so an unusual value shape
// cannot reject the whole posting.
type ldPosting struct {
	Title                         string          `json:"title"`
	Description                   string          `json:"description"`
	DatePosted                    string          `json:"datePosted"`
	ValidThrough                  string          `json:"validThrough"`
	EmploymentType                json.RawMessage `json:"employmentType"`
	JobLocationType               string          `json:"jobLocationType"`
	JobLocation                   ldPlaces        `json:"jobLocation"`
	ApplicantLocationRequirements ldNamedAreas    `json:"applicantLocationRequirements"`
	HiringOrganization            struct {
		Name string `json:"name"`
	} `json:"hiringOrganization"`
	BaseSalary json.RawMessage `json:"baseSalary"`
	Skills     []string        `json:"skills"`
	URL        string          `json:"url"`
}

type ldPlace struct {
	Address ldAddresses `json:"address"`
}

type ldPlaces []ldPlace

func (p *ldPlaces) UnmarshalJSON(b []byte) error {
	places, err := kit.OneOrMany[ldPlace](b)
	if err != nil {
		return err
	}
	*p = places
	return nil
}

type ldAddress struct {
	AddressLocality string          `json:"addressLocality"`
	AddressRegion   string          `json:"addressRegion"`
	AddressCountry  json.RawMessage `json:"addressCountry"`
}

type ldAddresses []ldAddress

func (a *ldAddresses) UnmarshalJSON(b []byte) error {
	addrs, err := kit.OneOrMany[ldAddress](b)
	if err != nil {
		return err
	}
	*a = addrs
	return nil
}

// country returns the address country code or name as written ("PT", "Portugal").
func (a ldAddress) country() string {
	var s string
	if json.Unmarshal(a.AddressCountry, &s) == nil {
		return strings.TrimSpace(s)
	}
	return ""
}

type ldNamedArea struct {
	Name string `json:"name"`
}

type ldNamedAreas []ldNamedArea

func (a *ldNamedAreas) UnmarshalJSON(b []byte) error {
	areas, err := kit.OneOrMany[ldNamedArea](b)
	if err != nil {
		return err
	}
	*a = areas
	return nil
}

func (a ldNamedAreas) names() []string {
	out := make([]string, 0, len(a))
	for _, n := range a {
		if s := strings.TrimSpace(n.Name); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// ldLocation renders the place names the posting states and normalizes its countries. A remote
// posting that names applicantLocationRequirements uses those countries alone: the office
// address is not where the work can be done, and the pipeline treats Countries as authoritative.
func ldLocation(places ldPlaces, applicants ldNamedAreas, remote bool) (string, []string) {
	var locs []string
	var addressCountries []string
	seenLoc := map[string]bool{}
	for _, place := range places {
		for _, addr := range place.Address {
			if loc := kit.DistinctJoin([]string{addr.AddressLocality, addr.AddressRegion}, ", ", strings.TrimSpace); loc != "" && !seenLoc[loc] {
				seenLoc[loc] = true
				locs = append(locs, loc)
			}
			if c := addr.country(); c != "" {
				addressCountries = append(addressCountries, c)
			}
		}
	}
	applicantNames := applicants.names()
	countries := addressCountries
	if remote && len(applicantNames) > 0 {
		countries = applicantNames
	}
	location := strings.Join(locs, "; ")
	if location == "" && len(applicantNames) > 0 {
		location = strings.Join(applicantNames, ", ")
	}
	if location == "" && len(countries) > 0 {
		location = countries[0]
	}
	if location == "" && remote {
		location = "Remote"
	}
	return location, kit.CountriesFromCodes(countries)
}

func ldRemote(jobLocationType string) bool {
	return strings.EqualFold(strings.TrimSpace(jobLocationType), "TELECOMMUTE")
}

func ldDescription(s string) string {
	return kit.SanitizeHTML(html.UnescapeString(s))
}

func ldPostedAt(s string) *time.Time {
	return kit.ParseRFC3339OrDate(s)
}

// ldDeadline parses validThrough without NotFuture: a deadline is expected to lie in the future.
func ldDeadline(s string) *time.Time {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05", "2006-01-02T15:04", time.DateOnly} {
		if t, err := time.Parse(layout, s); err == nil {
			return &t
		}
	}
	return nil
}

func applyLDSalary(j *kit.Job, raw json.RawMessage) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return
	}
	var s struct {
		Currency string `json:"currency"`
		Value    struct {
			Value    float64 `json:"value"`
			MinValue float64 `json:"minValue"`
			MaxValue float64 `json:"maxValue"`
			UnitText string  `json:"unitText"`
		} `json:"value"`
	}
	if json.Unmarshal(raw, &s) != nil {
		return
	}
	currency := strings.ToUpper(strings.TrimSpace(s.Currency))
	period := strings.ToLower(strings.TrimSpace(s.Value.UnitText))
	if currency == "" || !kit.IsSalaryPeriod(period) {
		return
	}
	lo := kit.RoundSalaryPart(s.Value.MinValue)
	if lo == nil {
		lo = kit.RoundSalaryPart(s.Value.Value)
	}
	hi := kit.RoundSalaryPart(s.Value.MaxValue)
	if hi == nil {
		hi = kit.RoundSalaryPart(s.Value.Value)
	}
	if lo == nil && hi == nil {
		return
	}
	j.SalaryMin, j.SalaryMax, j.SalaryCurrency, j.SalaryPeriod = lo, hi, currency, period
}
