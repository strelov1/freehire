package candidateprofile

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/strelov1/freehire/internal/platform/json"
	"golang.org/x/text/language"
	"golang.org/x/text/language/display"

	"github.com/strelov1/freehire/internal/identity/userprofile"
)

// ProfileReader supplies the job-search profile whose base location backstops a CV with none.
type ProfileReader interface {
	Get(ctx context.Context, userID int64) (userprofile.Profile, error)
}

// WithProfileLocation adds the job-search profile as the last source of the candidate's
// location. A location stated on the CV still wins: the base is a search preference, so it
// fills the gap rather than overriding the CV. Without it a required `address` field
// parked for a candidate whose CV states no location.
func (a *Assembler) WithProfileLocation(r ProfileReader) *Assembler {
	a.profiles = r
	return a
}

// locationPreferences returns the job-search profile's location preferences, or the zero
// value when there is no profile or it states none.
func (a *Assembler) locationPreferences(ctx context.Context, userID int64) (userprofile.LocationPreferences, error) {
	if a.profiles == nil {
		return userprofile.LocationPreferences{}, nil
	}
	profile, err := a.profiles.Get(ctx, userID)
	if errors.Is(err, userprofile.ErrNotFound) {
		return userprofile.LocationPreferences{}, nil
	}
	if err != nil {
		return userprofile.LocationPreferences{}, err
	}
	var prefs userprofile.LocationPreferences
	if len(profile.LocationPreferences) == 0 {
		return prefs, nil
	}
	if err := json.Unmarshal(profile.LocationPreferences, &prefs); err != nil {
		return userprofile.LocationPreferences{}, err
	}
	return prefs, nil
}

// baseLocation renders the profile's base as "City, Country" (or whichever is stated);
// empty when there is no profile or base.
func (a *Assembler) baseLocation(ctx context.Context, userID int64) (string, error) {
	prefs, err := a.locationPreferences(ctx, userID)
	if err != nil {
		return "", err
	}
	return formatBase(prefs.Base), nil
}

// workModes lists the profile's accepted work modes, sorted and comma-joined; empty when it
// states none.
func workModes(prefs userprofile.LocationPreferences) string {
	modes := slices.Clone(prefs.WorkModes)
	slices.Sort(modes)
	return strings.Join(modes, ", ")
}

// formatBase joins the base's city and English country name. An unknown country code is
// left out rather than printed raw ("Florianópolis, br" reads as a typo).
func formatBase(b userprofile.BaseLocation) string {
	parts := make([]string, 0, 2)
	if city := strings.TrimSpace(b.City); city != "" {
		parts = append(parts, city)
	}
	if region, err := language.ParseRegion(strings.TrimSpace(b.Country)); err == nil {
		if name := display.English.Regions().Name(region); name != "" {
			parts = append(parts, name)
		}
	}
	return strings.Join(parts, ", ")
}
