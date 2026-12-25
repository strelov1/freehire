package reminder

import (
	"context"
	"errors"
	"testing"
	"time"
)

func boolPtr(b bool) *bool { return &b }

// storedRule is an account with both digests on at a chosen time, so a merge
// that drops a consent or the time is visible.
func storedRule() Settings {
	return Settings{
		Enabled:                  true,
		Channels:                 []string{"email"},
		InboxDigestEnabled:       true,
		ApplicationDigestEnabled: true,
		DigestFrequency:          "interval",
		DigestTime:               durPtr(9 * time.Hour),
		DigestIntervalHours:      1,
	}
}

// A client that predates a consent (it sends neither) must not switch it off.
func TestPatchSettings_OmittedConsentsKeepTheStoredOnes(t *testing.T) {
	repo := &fakeRepo{settings: storedRule(), paid: true}
	got, err := New(repo).PatchSettings(context.Background(), 7, SettingsPatch{
		Enabled: boolPtr(true), Channels: []string{"email"}, DigestFrequency: "interval",
	})
	if err != nil {
		t.Fatalf("PatchSettings: %v", err)
	}
	if !got.InboxDigestEnabled || !got.ApplicationDigestEnabled {
		t.Errorf("omitted consents lost: inbox=%v application=%v", got.InboxDigestEnabled, got.ApplicationDigestEnabled)
	}
	if got.DigestTime == nil || *got.DigestTime != 9*time.Hour {
		t.Errorf("DigestTime = %v, want the stored 9h", got.DigestTime)
	}
}

// An explicit consent stands on its own, whichever the other one does.
func TestPatchSettings_ExplicitConsentOverridesTheStoredOne(t *testing.T) {
	repo := &fakeRepo{settings: storedRule(), paid: true}
	got, err := New(repo).PatchSettings(context.Background(), 7, SettingsPatch{
		Enabled:            boolPtr(true),
		Channels:           []string{"email"},
		DigestFrequency:    "interval",
		InboxDigestEnabled: boolPtr(false),
	})
	if err != nil {
		t.Fatalf("PatchSettings: %v", err)
	}
	if got.InboxDigestEnabled {
		t.Error("explicit inbox opt-out was ignored")
	}
	if !got.ApplicationDigestEnabled {
		t.Error("the omitted application consent was not kept")
	}
}

// The stored time is read for a digest the request did not mention, so the save
// cannot leave it without a time to fire at.
func TestPatchSettings_OmittedConsentOnInheritsTheStoredTime(t *testing.T) {
	for _, tc := range []struct {
		name string
		mut  func(*Settings)
	}{
		{"inbox on, application off", func(s *Settings) { s.ApplicationDigestEnabled = false }},
		{"application on, inbox off", func(s *Settings) { s.InboxDigestEnabled = false }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stored := storedRule()
			tc.mut(&stored)
			repo := &fakeRepo{settings: stored, paid: true}
			got, err := New(repo).PatchSettings(context.Background(), 7, SettingsPatch{
				Enabled: boolPtr(true), Channels: []string{"email"}, DigestFrequency: "interval",
			})
			if err != nil {
				t.Fatalf("PatchSettings: %v", err)
			}
			if got.DigestTime == nil || *got.DigestTime != 9*time.Hour {
				t.Errorf("DigestTime = %v, want the stored 9h", got.DigestTime)
			}
		})
	}
}

// Both consents explicitly off: there is no digest left to fire, so the time is
// not inherited.
func TestPatchSettings_NoDigestOnKeepsNoTime(t *testing.T) {
	repo := &fakeRepo{settings: storedRule(), paid: true}
	got, err := New(repo).PatchSettings(context.Background(), 7, SettingsPatch{
		Enabled:                  boolPtr(true),
		Channels:                 []string{"email"},
		DigestFrequency:          "interval",
		InboxDigestEnabled:       boolPtr(false),
		ApplicationDigestEnabled: boolPtr(false),
	})
	if err != nil {
		t.Fatalf("PatchSettings: %v", err)
	}
	if got.DigestTime != nil {
		t.Errorf("DigestTime = %v, want nil with no digest on", got.DigestTime)
	}
}

// A time the request sends wins over the stored one.
func TestPatchSettings_SentTimeWins(t *testing.T) {
	repo := &fakeRepo{settings: storedRule(), paid: true}
	got, err := New(repo).PatchSettings(context.Background(), 7, SettingsPatch{
		Enabled: boolPtr(true), Channels: []string{"email"}, DigestFrequency: "interval", DigestTime: durPtr(18 * time.Hour),
	})
	if err != nil {
		t.Fatalf("PatchSettings: %v", err)
	}
	if got.DigestTime == nil || *got.DigestTime != 18*time.Hour {
		t.Errorf("DigestTime = %v, want the sent 18h", got.DigestTime)
	}
}

// A digest turned on by name, with the other one off, takes the account's stored
// time instead of being refused for not sending one.
func TestPatchSettings_ExplicitConsentInheritsTheStoredTime(t *testing.T) {
	for _, freq := range []string{"daily", "interval"} {
		t.Run(freq, func(t *testing.T) {
			stored := storedRule()
			stored.ApplicationDigestEnabled = false
			repo := &fakeRepo{settings: stored, paid: true}
			got, err := New(repo).PatchSettings(context.Background(), 7, SettingsPatch{
				Enabled: boolPtr(true), Channels: []string{"email"}, DigestFrequency: freq, InboxDigestEnabled: boolPtr(true),
			})
			if err != nil {
				t.Fatalf("PatchSettings: %v", err)
			}
			if got.DigestTime == nil || *got.DigestTime != 9*time.Hour {
				t.Errorf("DigestTime = %v, want the stored 9h", got.DigestTime)
			}
		})
	}
}

// With no time sent and none stored there is nothing to inherit: a daily rule is
// still refused.
func TestPatchSettings_DailyWithoutAnyTimeIsRefused(t *testing.T) {
	stored := storedRule()
	stored.DigestTime = nil
	repo := &fakeRepo{settings: stored, paid: true}
	_, err := New(repo).PatchSettings(context.Background(), 7, SettingsPatch{
		Enabled: boolPtr(true), Channels: []string{"email"}, DigestFrequency: "daily",
		InboxDigestEnabled: boolPtr(true), ApplicationDigestEnabled: boolPtr(false),
	})
	if !errors.Is(err, ErrMissingDigestTime) {
		t.Fatalf("err = %v, want ErrMissingDigestTime", err)
	}
}

// Turning a digest on newly still needs a paid plan, whichever path wrote it.
func TestPatchSettings_NewConsentStillNeedsThePaidPlan(t *testing.T) {
	stored := storedRule()
	stored.InboxDigestEnabled = false
	for _, paid := range []bool{false, true} {
		repo := &fakeRepo{settings: stored, paid: paid}
		_, err := New(repo).PatchSettings(context.Background(), 7, SettingsPatch{
			Enabled: boolPtr(true), Channels: []string{"email"}, DigestFrequency: "interval", InboxDigestEnabled: boolPtr(true),
		})
		if paid && err != nil {
			t.Fatalf("paid: err = %v, want nil", err)
		}
		if !paid && err == nil {
			t.Fatal("free account enabled a digest")
		}
	}
}

// A failed read of the stored rule must not be swallowed: the merge has nothing
// to fall back on.
func TestPatchSettings_StoredRuleReadFailureIsReturned(t *testing.T) {
	repo := &fakeRepo{settingsErr: errors.New("database unavailable")}
	_, err := New(repo).PatchSettings(context.Background(), 7, SettingsPatch{Enabled: boolPtr(true), Channels: []string{"email"}})
	if err == nil || !errors.Is(err, repo.settingsErr) {
		t.Fatalf("err = %v, want the repository error", err)
	}
}
