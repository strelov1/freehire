package handler

import (
	"context"

	"github.com/strelov1/freehire/internal/platform/db"
)

// stubVersions is the session-generation loader the handler tests mount their routes
// with. Accounts start at generation 1 and none of these tests revoke a session, so a
// constant is exactly right here — revocation itself is covered where it lives, in
// internal/identity/auth (middleware) and internal/platform/db (the counter's SQL).
type stubVersions struct{ version int32 }

func (s stubVersions) ResolveSessionVersion(context.Context, db.ResolveSessionVersionParams) (int32, error) {
	return s.version, nil
}

// testVersions is the shared instance; testTokenVersion is the generation its tokens
// must be minted with to match.
var testVersions = stubVersions{version: testTokenVersion}

const testTokenVersion = 1
