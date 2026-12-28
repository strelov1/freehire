package candidateprofile

import (
	"context"
	"testing"

	"github.com/strelov1/freehire/internal/identity/userprofile"
	"github.com/strelov1/freehire/internal/platform/json"
)

func TestFormatBase(t *testing.T) {
	cases := []struct {
		base userprofile.BaseLocation
		want string
	}{
		{userprofile.BaseLocation{City: "Florianópolis", Country: "br"}, "Florianópolis, Brazil"},
		{userprofile.BaseLocation{Country: "de"}, "Germany"},
		{userprofile.BaseLocation{City: "Lisbon"}, "Lisbon"},
		// An unknown code is left out, not printed raw.
		{userprofile.BaseLocation{City: "Somewhere", Country: "zz-not-a-code"}, "Somewhere"},
		{userprofile.BaseLocation{}, ""},
	}
	for _, c := range cases {
		if got := formatBase(c.base); got != c.want {
			t.Errorf("formatBase(%+v) = %q, want %q", c.base, got, c.want)
		}
	}
}

type fakeProfiles struct{ prefs string }

func (f fakeProfiles) Get(context.Context, int64) (userprofile.Profile, error) {
	return userprofile.Profile{LocationPreferences: json.RawMessage(f.prefs)}, nil
}
