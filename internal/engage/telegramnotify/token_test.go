package telegramnotify

import (
	"errors"
	"testing"
	"time"

	"github.com/strelov1/freehire/internal/platform/regexp"
)

func TestLinkTokens_RoundTrip(t *testing.T) {
	lt := NewLinkTokens("secret", 10*time.Minute)
	tok := lt.Issue(42)
	uid, err := lt.Parse(tok)
	if err != nil || uid != 42 {
		t.Errorf("Parse = %d, %v; want 42, nil", uid, err)
	}
}

// TestLinkTokens_TelegramStartParamSafe guards the bug that broke linking in prod:
// a JWT token exceeded Telegram's deep-link `start` limit (1–64 chars,
// [A-Za-z0-9_-]) and was silently dropped. The token MUST fit that constraint.
func TestLinkTokens_TelegramStartParamSafe(t *testing.T) {
	tok := NewLinkTokens("secret", 10*time.Minute).Issue(9223372036854775807) // max int64
	if len(tok) < 1 || len(tok) > 64 {
		t.Errorf("token length = %d, want 1..64 (Telegram start-param limit)", len(tok))
	}
	if !regexp.MustCompile(`^[A-Za-z0-9_-]+$`).MatchString(tok) {
		t.Errorf("token %q has chars outside [A-Za-z0-9_-] (Telegram start-param alphabet)", tok)
	}
}

func TestLinkTokens_Expired(t *testing.T) {
	lt := NewLinkTokens("secret", -time.Minute) // already expired
	tok := lt.Issue(1)
	if _, err := lt.Parse(tok); !errors.Is(err, ErrInvalidToken) {
		t.Errorf("Parse(expired) err = %v, want ErrInvalidToken", err)
	}
}

func TestLinkTokens_WrongSecretRejected(t *testing.T) {
	tok := NewLinkTokens("real", time.Minute).Issue(1)
	if _, err := NewLinkTokens("forged", time.Minute).Parse(tok); !errors.Is(err, ErrInvalidToken) {
		t.Errorf("Parse with wrong secret err = %v, want ErrInvalidToken", err)
	}
}

func TestLinkTokens_GarbageRejected(t *testing.T) {
	lt := NewLinkTokens("secret", time.Minute)
	for _, bad := range []string{"", "not-base64-!!!", "short", "/start"} {
		if _, err := lt.Parse(bad); !errors.Is(err, ErrInvalidToken) {
			t.Errorf("Parse(%q) err = %v, want ErrInvalidToken", bad, err)
		}
	}
}

// TestLinkTokens_PurposeIsolated guards domain separation: a token minted for one
// purpose must not verify under another, even with the same secret.
func TestLinkTokens_PurposeIsolated(t *testing.T) {
	tok := NewLinkTokens("secret", time.Minute).Issue(1)
	other := NewLinkTokens("secret", time.Minute)
	other.purpose = "other-purpose"
	if _, err := other.Parse(tok); !errors.Is(err, ErrInvalidToken) {
		t.Errorf("Parse under a different purpose err = %v, want ErrInvalidToken", err)
	}
}
