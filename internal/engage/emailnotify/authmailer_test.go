package emailnotify

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/strelov1/freehire/internal/engage/emailprefs"
)

// recordingSender captures the last rendered message instead of touching SES.
type recordingSender struct {
	from, to, subject, html, text string
	group                         emailprefs.Group
	unsubscribeURL                string
	err                           error
	sends                         int
}

func (r *recordingSender) Send(_ context.Context, m Message) error {
	if r.err != nil {
		return r.err
	}
	r.sends++
	r.from, r.to, r.subject, r.html, r.text = m.From, m.To, m.Subject, m.HTML, m.Text
	r.group, r.unsubscribeURL = m.Group, m.UnsubscribeURL
	return nil
}

func TestAuthMailer_SendsTheVerificationCode(t *testing.T) {
	sender := &recordingSender{}
	m := NewAuthMailer(sender, "no-reply@freehire.me", "https://freehire.me")

	if err := m.SendVerificationCode(context.Background(), "user@example.test", "123456"); err != nil {
		t.Fatalf("SendVerificationCode: %v", err)
	}
	if sender.sends != 1 {
		t.Fatalf("sends = %d, want 1", sender.sends)
	}
	if sender.to != "user@example.test" {
		t.Errorf("to = %q, want the account's address", sender.to)
	}
	// The header carries a display name over the configured address: a message list
	// showing a bare address renders it as "no-reply", which identifies nobody.
	if !strings.Contains(sender.from, "no-reply@freehire.me") || !strings.Contains(sender.from, "freehire") {
		t.Errorf("from = %q, want the configured address behind a readable name", sender.from)
	}
	if !strings.Contains(sender.text, "123456") {
		t.Errorf("plain-text body does not carry the code: %q", sender.text)
	}
	if !strings.Contains(sender.html, "123456") {
		t.Errorf("HTML body does not carry the code: %q", sender.html)
	}
	if sender.subject == "" {
		t.Error("the mail has no subject")
	}
}

func TestAuthMailer_SendsTheResetCode(t *testing.T) {
	sender := &recordingSender{}
	m := NewAuthMailer(sender, "no-reply@freehire.me", "https://freehire.me")

	if err := m.SendPasswordResetCode(context.Background(), "user@example.test", "654321"); err != nil {
		t.Fatalf("SendPasswordResetCode: %v", err)
	}
	if !strings.Contains(sender.text, "654321") || !strings.Contains(sender.html, "654321") {
		t.Error("the reset mail does not carry the code in both bodies")
	}
	if strings.EqualFold(sender.subject, "") {
		t.Error("the reset mail has no subject")
	}
}

func TestAuthMailer_SendsTheSignInCode(t *testing.T) {
	sender := &recordingSender{}
	m := NewAuthMailer(sender, "no-reply@freehire.me", "https://freehire.me")

	if err := m.SendSignInCode(context.Background(), "user@example.test", "418205"); err != nil {
		t.Fatalf("SendSignInCode: %v", err)
	}
	if !strings.Contains(sender.text, "418205") || !strings.Contains(sender.html, "418205") {
		t.Error("the sign-in mail does not carry the code in both bodies")
	}
	if sender.subject == "" {
		t.Error("the sign-in mail has no subject")
	}
}

func TestAuthMailer_SendsTheEmployerClaimCode(t *testing.T) {
	sender := &recordingSender{}
	m := NewAuthMailer(sender, "no-reply@freehire.me", "https://freehire.me")

	if err := m.SendClaimVerificationCode(context.Background(), "hr@acme.test", "789012"); err != nil {
		t.Fatalf("SendClaimVerificationCode: %v", err)
	}
	if sender.to != "hr@acme.test" {
		t.Errorf("to = %q, want the claimed work email", sender.to)
	}
	if !strings.Contains(sender.text, "789012") || !strings.Contains(sender.html, "789012") {
		t.Error("the claim mail does not carry the code in both bodies")
	}
}

func TestAuthMailer_TheThreeMailsAreDistinguishable(t *testing.T) {
	verify, reset, claim := &recordingSender{}, &recordingSender{}, &recordingSender{}
	if err := NewAuthMailer(verify, "f@x.test", "https://freehire.me").
		SendVerificationCode(context.Background(), "u@x.test", "111111"); err != nil {
		t.Fatalf("SendVerificationCode: %v", err)
	}
	if err := NewAuthMailer(reset, "f@x.test", "https://freehire.me").
		SendPasswordResetCode(context.Background(), "u@x.test", "222222"); err != nil {
		t.Fatalf("SendPasswordResetCode: %v", err)
	}
	if err := NewAuthMailer(claim, "f@x.test", "https://freehire.me").
		SendClaimVerificationCode(context.Background(), "hr@acme.test", "333333"); err != nil {
		t.Fatalf("SendClaimVerificationCode: %v", err)
	}
	if verify.subject == reset.subject || verify.subject == claim.subject || reset.subject == claim.subject {
		t.Errorf("subjects are not all distinct: verify=%q reset=%q claim=%q", verify.subject, reset.subject, claim.subject)
	}
}

func TestAuthMailer_PropagatesASendFailure(t *testing.T) {
	m := NewAuthMailer(&recordingSender{err: errors.New("ses throttled")}, "f@x.test", "https://freehire.me")

	if err := m.SendVerificationCode(context.Background(), "u@x.test", "123456"); err == nil {
		t.Error("a transport failure must reach the caller, which decides whether it is fatal")
	}
}

// The code is the credential in the mail, so it must never leak into a link the mail
// client (or a proxy) might prefetch.
func TestAuthMailer_DoesNotPutTheCodeInAURL(t *testing.T) {
	sender := &recordingSender{}
	m := NewAuthMailer(sender, "f@x.test", "https://freehire.me")

	if err := m.SendVerificationCode(context.Background(), "u@x.test", "123456"); err != nil {
		t.Fatalf("SendVerificationCode: %v", err)
	}
	for _, body := range []string{sender.html, sender.text} {
		for _, line := range strings.Fields(body) {
			if strings.HasPrefix(line, "http") && strings.Contains(line, "123456") {
				t.Errorf("the code rides in a URL (%q); a prefetching client would burn it", line)
			}
		}
	}
}
