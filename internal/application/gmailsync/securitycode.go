package gmailsync

import (
	"context"
	"errors"
	"fmt"
	"html"
	"slices"
	"strings"
	"time"

	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/regexp"
	"github.com/strelov1/freehire/internal/platform/tokencrypt"
)

// greenhouseCodeQuery finds Greenhouse's "Security code for your application to <Company>"
// email. in:anywhere because a first message from a sender can land in spam.
const greenhouseCodeQuery = `from:greenhouse-mail.io subject:"security code for your application" in:anywhere`

// securityCodeRe reads the code from the email's one fixed sentence ("Copy and paste this
// code into the security code field on your application: XXXXXXXX"). Anchored on that
// sentence, never "the first 8-character token", so a footer or tracking id is never typed
// into an employer's form.
var securityCodeRe = regexp.MustCompile(`(?i)security code field on your application:\s*([A-Za-z0-9]{8})\b`)

var tagRe = regexp.MustCompile(`<[^>]+>`)

// ExtractSecurityCode returns the code in one Greenhouse security-code email, reading the text
// body first and the HTML body (tags stripped) when the text has none.
func ExtractSecurityCode(m Message) (string, bool) {
	for _, body := range []string{m.BodyText, html.UnescapeString(tagRe.ReplaceAllString(m.BodyHTML, " "))} {
		if sm := securityCodeRe.FindStringSubmatch(strings.Join(strings.Fields(body), " ")); sm != nil {
			return sm[1], true
		}
	}
	return "", false
}

// ErrNoGmail means the candidate has no Gmail grant this worker may use.
var ErrNoGmail = errors.New("gmailsync: no connected gmail")

// grantStore is the slice of db.Queries SecurityCodes reads.
type grantStore interface {
	GetGoogleGrant(ctx context.Context, userID int64) (db.GetGoogleGrantRow, error)
}

// readableGrant returns the encrypted refresh token of userID's grant when it may read mail
// now: connected, and consented to gmail.readonly (a calendar-only grant is not).
func (s *SecurityCodes) readableGrant(ctx context.Context, userID int64) (string, bool) {
	g, err := s.grants.GetGoogleGrant(ctx, userID)
	if err != nil || g.Status != "connected" || g.RefreshTokenEnc == "" || !slices.Contains(g.Scopes, GmailReadonlyScope) {
		return "", false
	}
	return g.RefreshTokenEnc, true
}

// SecurityCodes reads Greenhouse application security codes straight from a candidate's
// connected Gmail, the moment an application asks for one; the 15-minute sync is far too slow
// for a form that is waiting.
type SecurityCodes struct {
	grants    grantStore
	cipher    *tokencrypt.Cipher
	newReader func(ctx context.Context, refreshToken string) MailboxSearcher
}

// NewSecurityCodes builds a finder over the stored grants and the Google OAuth client.
func NewSecurityCodes(q *db.Queries, cipher *tokencrypt.Cipher, connector *Connector) *SecurityCodes {
	return &SecurityCodes{
		grants: q,
		cipher: cipher,
		newReader: func(ctx context.Context, refresh string) MailboxSearcher {
			// apiReader implements MailboxSearcher; the factory's GmailReader type hides it.
			return connector.ReaderFactory()(ctx, refresh, nil).(MailboxSearcher)
		},
	}
}

// Connected reports whether userID has a Gmail grant that may read mail now. Any read error
// is "no": the caller then runs the unchanged task, which parks on a code prompt as before.
func (s *SecurityCodes) Connected(ctx context.Context, userID int64) bool {
	_, ok := s.readableGrant(ctx, userID)
	return ok
}

// Find returns the code from the newest Greenhouse security-code email received at or after
// since, or ok=false when none has arrived yet. ErrNoGmail when the grant is not usable.
func (s *SecurityCodes) Find(ctx context.Context, userID int64, since time.Time) (code string, ok bool, err error) {
	enc, usable := s.readableGrant(ctx, userID)
	if !usable {
		return "", false, ErrNoGmail
	}
	refresh, err := s.cipher.Decrypt(enc)
	if err != nil {
		return "", false, fmt.Errorf("gmailsync: decrypt grant: %w", err)
	}
	// after: has one-second resolution and is inclusive enough for "since the run started".
	query := fmt.Sprintf("%s after:%d", greenhouseCodeQuery, since.Unix())
	found, err := s.newReader(ctx, refresh).Search(ctx, query, 5)
	if err != nil {
		return "", false, err
	}
	var newestAt time.Time
	for _, m := range found {
		if m.ReceivedAt.Before(since) {
			continue
		}
		if c, has := ExtractSecurityCode(m); has && (!ok || m.ReceivedAt.After(newestAt)) {
			code, ok, newestAt = c, true, m.ReceivedAt
		}
	}
	return code, ok, nil
}
