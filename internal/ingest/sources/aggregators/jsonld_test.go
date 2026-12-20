package aggregators

import (
	"slices"
	"testing"

	"github.com/strelov1/freehire/internal/platform/json"
)

// A TELECOMMUTE posting can carry the employer's office country beside the countries it accepts
// applicants from; the applicant countries are the authoritative geography for a remote role.
func TestLDLocationRemoteUsesApplicantCountries(t *testing.T) {
	var p ldPosting
	raw := `{
		"jobLocation": {"@type": "Place", "address": {"@type": "PostalAddress", "addressCountry": "PT"}},
		"applicantLocationRequirements": {"@type": "Country", "name": "Spain"}
	}`
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		t.Fatal(err)
	}
	loc, countries := ldLocation(p.JobLocation, p.ApplicantLocationRequirements, true)
	if loc != "Spain" || !slices.Equal(countries, []string{"es"}) {
		t.Errorf("remote location = %q countries = %v, want Spain and only es (office PT excluded)", loc, countries)
	}
	_, countries = ldLocation(p.JobLocation, p.ApplicantLocationRequirements, false)
	if !slices.Equal(countries, []string{"pt"}) {
		t.Errorf("nonremote countries = %v, want the address country pt", countries)
	}
}
