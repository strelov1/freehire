package gmailsync

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/tokencrypt"
)

// The real Greenhouse email, as stored on production: HTML only, the code after one fixed sentence.
const greenhouseCodeHTML = `<html><body><p>Copy and paste this code into the security code field on your application:</p>
<h1 style="x">aB3dE5gH</h1><p>After you enter the code, resubmit your application.</p>
<p>&copy; 2026 Greenhouse 18 West 18th Street, 11th Floor, New York, NY 10011, USA</p></body></html>`

func TestExtractSecurityCode_ReadsTheCodeFromTheHTMLBody(t *testing.T) {
	code, ok := ExtractSecurityCode(Message{BodyHTML: greenhouseCodeHTML})
	if !ok || code != "aB3dE5gH" {
		t.Fatalf("code = %q, %v; want aB3dE5gH", code, ok)
	}
}

func TestExtractSecurityCode_ReadsTheTextBody(t *testing.T) {
	code, ok := ExtractSecurityCode(Message{BodyText: "Copy and paste this code into the security code field on your application: 72227279 After you enter the code"})
	if !ok || code != "72227279" {
		t.Fatalf("code = %q, %v; want 72227279", code, ok)
	}
}

// Without the anchoring sentence nothing is a code, however code-like a token looks.
func TestExtractSecurityCode_IgnoresAnyOtherEightCharacterToken(t *testing.T) {
	if code, ok := ExtractSecurityCode(Message{BodyText: "Your reference ABCD1234 for application 99887766"}); ok {
		t.Fatalf("code = %q, want none", code)
	}
}

type fakeGrants struct {
	row db.GetGoogleGrantRow
	err error
}

func (f fakeGrants) GetGoogleGrant(context.Context, int64) (db.GetGoogleGrantRow, error) {
	return f.row, f.err
}

type fakeSearcher struct {
	query string
	found []Message
}

func (f *fakeSearcher) Search(_ context.Context, q string, _ int) ([]Message, error) {
	f.query = q
	return f.found, nil
}

func newTestCodes(t *testing.T, status string, found []Message) (*SecurityCodes, *fakeSearcher) {
	t.Helper()
	return newTestCodesWithScopes(t, status, []string{GmailReadonlyScope, CalendarScope}, found)
}

func newTestCodesWithScopes(t *testing.T, status string, scopes []string, found []Message) (*SecurityCodes, *fakeSearcher) {
	t.Helper()
	cipher, err := tokencrypt.New([]byte(strings.Repeat("k", 32)))
	if err != nil {
		t.Fatal(err)
	}
	enc, err := cipher.Encrypt("refresh")
	if err != nil {
		t.Fatal(err)
	}
	s := &fakeSearcher{found: found}
	return &SecurityCodes{
		grants:    fakeGrants{row: db.GetGoogleGrantRow{RefreshTokenEnc: enc, Status: status, Scopes: scopes}},
		cipher:    cipher,
		newReader: func(context.Context, string) MailboxSearcher { return s },
	}, s
}

func TestSecurityCodes_FindTakesTheNewestCodeSinceTheRunStarted(t *testing.T) {
	since := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	mail := func(code string, at time.Time) Message {
		return Message{BodyText: "security code field on your application: " + code, ReceivedAt: at}
	}
	codes, s := newTestCodes(t, "connected", []Message{
		mail("OLDOLD11", since.Add(-time.Hour)),
		mail("FIRST222", since.Add(10*time.Second)),
		mail("NEWEST33", since.Add(40*time.Second)),
	})
	code, ok, err := codes.Find(context.Background(), 1, since)
	if err != nil || !ok || code != "NEWEST33" {
		t.Fatalf("Find = %q, %v, %v; want NEWEST33", code, ok, err)
	}
	if !strings.Contains(s.query, "from:greenhouse-mail.io") || !strings.Contains(s.query, "after:1796810400") {
		t.Errorf("query = %q, want the Greenhouse sender and the run's start", s.query)
	}
}

func TestSecurityCodes_FindWithNoCodeYetIsNotAnError(t *testing.T) {
	codes, _ := newTestCodes(t, "connected", nil)
	if code, ok, err := codes.Find(context.Background(), 1, time.Now()); err != nil || ok {
		t.Fatalf("Find = %q, %v, %v; want not found and no error", code, ok, err)
	}
}

// A grant that needs re-consent is not used: its refresh token no longer works.
func TestSecurityCodes_OnlyAConnectedGrantIsUsed(t *testing.T) {
	codes, _ := newTestCodes(t, "needs_reconsent", []Message{{BodyText: "security code field on your application: AAAABBBB"}})
	if codes.Connected(context.Background(), 1) {
		t.Error("Connected = true for a grant that needs re-consent")
	}
	if _, _, err := codes.Find(context.Background(), 1, time.Time{}); !errors.Is(err, ErrNoGmail) {
		t.Errorf("Find err = %v, want ErrNoGmail", err)
	}
}

// A connected grant that never consented to reading mail (calendar only) cannot read the code.
func TestSecurityCodes_AGrantWithoutTheReadScopeIsNotUsed(t *testing.T) {
	codes, _ := newTestCodesWithScopes(t, "connected", []string{CalendarScope}, nil)
	if codes.Connected(context.Background(), 1) {
		t.Error("Connected = true for a grant without gmail.readonly")
	}
}
