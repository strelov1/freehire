package main

import (
	"log"

	"github.com/strelov1/freehire/internal/application/gmailsync"
	"github.com/strelov1/freehire/internal/platform/config"
	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/tokencrypt"
)

// securityCodes builds the reader for Greenhouse's emailed application security code, or nil
// when this host cannot read candidates' Gmail (no Google OAuth client or GMAIL_TOKEN_KEY):
// then a code prompt parks the attempt, as before.
func securityCodes(cfg config.Settings, queries *db.Queries) *gmailsync.SecurityCodes {
	g := cfg.OAuth["google"]
	if g.ClientID == "" || g.ClientSecret == "" || len(cfg.GmailTokenKey) != 32 {
		log.Print("auto-apply: Gmail not configured — an emailed security code parks the attempt")
		return nil
	}
	cipher, err := tokencrypt.New(cfg.GmailTokenKey)
	if err != nil {
		log.Printf("auto-apply: gmail token key: %v — an emailed security code parks the attempt", err)
		return nil
	}
	return gmailsync.NewSecurityCodes(queries, cipher, gmailsync.NewConnector(g.ClientID, g.ClientSecret, cfg.FrontendOrigin))
}
