package handler

import (
	"context"
	"time"

	"github.com/strelov1/freehire/internal/application/gmailsync"
	"github.com/strelov1/freehire/internal/application/mailrecall"
	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/tokencrypt"
)

// gmailMailboxes mints a per-caller view of their connected Gmail for the recall sweep.
//
// A factory because the credential is per user: `For` answers nil without a grant, which
// the recall service reads as "fall back to stored mail" (hosted-address and harness
// callers), so the handler need not know the tier.
type gmailMailboxes struct {
	store     *gmailsync.DBStore
	cipher    *tokencrypt.Cipher
	connector *gmailsync.Connector
}

func newGmailMailboxes(queries *db.Queries, cipher *tokencrypt.Cipher, connector *gmailsync.Connector) *gmailMailboxes {
	return &gmailMailboxes{store: gmailsync.NewDBStore(queries), cipher: cipher, connector: connector}
}

// For returns the caller's mailbox, or nil when they have no usable Gmail grant.
//
// A missing or unreadable credential is nil, not an error: the stored path still serves them.
func (g *gmailMailboxes) For(ctx context.Context, userID int64) mailrecall.Mailbox {
	if g == nil || g.connector == nil || g.cipher == nil {
		return nil
	}
	enc, err := g.store.RefreshToken(ctx, userID)
	if err != nil || enc == "" {
		return nil
	}
	refresh, err := g.cipher.Decrypt(enc)
	if err != nil {
		return nil
	}
	reader := g.connector.ReaderFactory()(ctx, refresh, nil)
	searcher, ok := reader.(gmailsync.MailboxSearcher)
	if !ok {
		return nil
	}
	return &gmailMailbox{
		searcher: searcher,
		reader:   reader,
		store:    g.store,
	}
}

// maxSearchResults bounds one search. The query is already scoped to one employer and
// window, so this only guards against a pathological employer name.
const maxSearchResults = 25

// gmailMailbox is one caller's Gmail, for the length of one request.
type gmailMailbox struct {
	searcher gmailsync.MailboxSearcher
	reader   gmailsync.GmailReader
	store    *gmailsync.DBStore
}

// Search asks Gmail for this employer's mail inside the window.
//
// The query is gmailsync's to build: it owns the ATS vocabulary and the gate that keeps a
// company-name search away from personal correspondence.
func (m *gmailMailbox) Search(ctx context.Context, company, role string, since, until time.Time) ([]mailrecall.Message, error) {
	found, err := m.searcher.Search(ctx, gmailsync.BuildRecallQuery(company, role, since, until), maxSearchResults)
	if err != nil {
		return nil, err
	}
	out := make([]mailrecall.Message, 0, len(found))
	for _, f := range found {
		out = append(out, mailrecall.Message{
			ProviderID: f.ID, FromAddr: f.FromAddr, FromName: f.FromName,
			Subject: f.Subject, BodyText: f.BodyText, BodyHTML: f.BodyHTML,
			ReceivedAt: f.ReceivedAt, ICalUID: f.CalendarUID,
		})
	}
	return out, nil
}

// Import stores one message the caller chose. It is not part of mailrecall.Mailbox — the
// sweep may only look — and is reached from the link handler instead.
func (m *gmailMailbox) Import(ctx context.Context, userID int64, providerID string) error {
	return gmailsync.ImportMessage(ctx, m.reader, m.store, userID, providerID)
}
