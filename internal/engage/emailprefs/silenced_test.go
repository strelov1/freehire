package emailprefs_test

import (
	"context"
	"testing"

	"github.com/strelov1/freehire/internal/engage/emailprefs"
	"github.com/strelov1/freehire/internal/platform/db"
)

// allOffStore is an account that turned every switchable group off.
type allOffStore struct{ emailprefs.Store }

func (allOffStore) GetEmailPrefs(context.Context, int64) (db.GetEmailPrefsRow, error) {
	return db.GetEmailPrefsRow{}, nil
}

// Essential mail (address verification, password reset) has no switch, so even an account
// with every group off still receives it.
func TestEssentialMailIsNeverSilenced(t *testing.T) {
	s := emailprefs.NewService(allOffStore{}, "secret")
	if s.Silenced(context.Background(), 42, emailprefs.GroupEssential) {
		t.Error("essential mail reported silenced")
	}
	for _, g := range emailprefs.SilenceableGroups() {
		if !s.Silenced(context.Background(), 42, g) {
			t.Errorf("group %q with its switch off reported not silenced", g)
		}
	}
}
