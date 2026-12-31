package llmkey

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/pgconv"
)

// Queries is the slice of the generated query surface the resolver needs. *db.Queries
// satisfies it; tests supply a fake.
type Queries interface {
	GetUserLLMKey(ctx context.Context, id int64) (db.GetUserLLMKeyRow, error)
	ClaimUserLLMKey(ctx context.Context, arg db.ClaimUserLLMKeyParams) (db.ClaimUserLLMKeyRow, error)
	ClearUserLLMKey(ctx context.Context, arg db.ClearUserLLMKeyParams) error
}

// Resolver hands out the credential an account is known by on the gateway, minting one on
// first use. Failure is the empty string, not an error, so `client.As(resolver.For(ctx, id),
// tag)` is always safe: losing attribution costs a report line, failing the call costs the
// user their answer.
type Resolver struct {
	q       Queries
	gateway *Client

	// patience is how long For waits for a mint before it answers ""; zero means
	// mintPatience. A field so a test can shorten it.
	patience time.Duration
}

// mintPatience is how long a caller waits for its mint. The admin timeout again: a gateway
// that has not answered by then is already degrading the request, and a call must not wait
// longer for attribution.
const mintPatience = requestTimeout

// NewResolver wires the resolver. A nil gateway means nothing is ever minted and every
// lookup reports "".
func NewResolver(q Queries, gateway *Client) *Resolver {
	return &Resolver{q: q, gateway: gateway}
}

// For returns the credential this account's calls should travel on, or "" to spend on the
// service credential instead. Nil-safe.
func (r *Resolver) For(ctx context.Context, userID int64) string {
	if r == nil || r.gateway == nil || r.q == nil {
		return ""
	}
	stored, ok := r.read(ctx, userID)
	if !ok {
		// An unreadable store is not an account without a credential; minting on it would
		// issue an unstorable key per call while the database is down.
		return ""
	}
	if stored.Secret != "" {
		return stored.Secret
	}
	return r.mint(ctx, userID).Secret
}

// Stored returns the credential this account already has, or ""; it never mints. Usage
// reads use it so that merely opening a page does not create a credential. Nil-safe.
func (r *Resolver) Stored(ctx context.Context, userID int64) Credential {
	stored, _ := r.read(ctx, userID)
	return stored
}

// read returns the stored credential and whether the store could be read. "None yet"
// invites minting; "database did not answer" must not.
func (r *Resolver) read(ctx context.Context, userID int64) (Credential, bool) {
	if r == nil || r.q == nil {
		return Credential{}, false
	}
	stored, err := r.q.GetUserLLMKey(ctx, userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Credential{}, true // a real account with no credential yet
	}
	if err != nil {
		log.Printf("llmkey: read credential for user %d: %v", userID, err)
		return Credential{}, false
	}
	return Credential{ID: stored.LlmKeyID, Secret: stored.LlmKey}, true
}

// mint issues a credential and stores it. Two concurrent first calls both mint, the
// database admits one, and the loser adopts the winner's value and revokes its own.
//
// The mint runs on a context detached from the caller's, and the caller waits for it only
// so long. A create the gateway finishes after the caller stopped waiting still issues a
// key, and its value is in that one response and nowhere else: abandoned, the key would
// sit at the gateway active and unreferenced, holding the account's name, and the
// account's next mint would be refused that name. So whichever way the wait ends, the mint
// runs to its own deadline and is then stored or revoked. The caller reads "" meanwhile
// and spends on the service credential, exactly as for any gateway too slow to answer.
func (r *Resolver) mint(ctx context.Context, userID int64) Credential {
	runCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), mintTimeout)
	done := make(chan mintOutcome, 1)
	go func() {
		cred, err := r.gateway.Mint(runCtx, userID)
		done <- mintOutcome{cred: cred, err: err}
	}()

	timer := time.NewTimer(r.wait())
	defer timer.Stop()
	select {
	case out := <-done:
		cred := r.settle(runCtx, userID, out)
		cancel()
		return cred
	case <-ctx.Done():
	case <-timer.C:
	}
	log.Printf("llmkey: mint for user %d outlasted the request; storing it when the gateway answers", userID)
	go func() {
		defer cancel()
		r.settle(runCtx, userID, <-done)
	}()
	return Credential{}
}

// mintOutcome is the mint's answer, on its way to settle whichever goroutine receives it.
type mintOutcome struct {
	cred Credential
	err  error
}

// settle stores a minted credential for the account, or revokes it when it cannot be
// stored. The same whichever way the caller's wait ended, which is why the caller's context
// is not among its arguments: ctx is the mint's own, detached and still live.
func (r *Resolver) settle(ctx context.Context, userID int64, out mintOutcome) Credential {
	if out.err != nil {
		log.Printf("llmkey: mint credential for user %d: %v", userID, out.err)
		return Credential{}
	}

	claimed, err := r.q.ClaimUserLLMKey(ctx, db.ClaimUserLLMKeyParams{
		ID:       userID,
		LlmKey:   pgconv.TextValid(out.cred.Secret),
		LlmKeyID: pgconv.TextValid(out.cred.ID),
	})
	switch {
	case err == nil:
		return Credential{ID: claimed.LlmKeyID, Secret: claimed.LlmKey}
	case errors.Is(err, pgx.ErrNoRows):
		// Somebody else claimed first; ours is unreferenced and must go.
		r.revoke(ctx, out.cred.ID)
		winner, err := r.q.GetUserLLMKey(ctx, userID)
		if err != nil {
			log.Printf("llmkey: re-read credential for user %d: %v", userID, err)
			return Credential{}
		}
		return Credential{ID: winner.LlmKeyID, Secret: winner.LlmKey}
	default:
		// A live credential the database will never point at again: revoke it.
		log.Printf("llmkey: store credential for user %d: %v", userID, err)
		r.revoke(ctx, out.cred.ID)
		return Credential{}
	}
}

// wait is how long a caller waits for its mint.
func (r *Resolver) wait() time.Duration {
	if r.patience > 0 {
		return r.patience
	}
	return mintPatience
}

// Forget drops a credential the gateway refused so the next call mints a replacement.
// Nil-safe.
//
// The row is cleared first so the next call works. The gateway side blocks rather than
// deletes: a forgotten credential and one Revoke just blocked for account deletion both
// answer 401, and deleting would erase the spend history Revoke kept. Blocking an
// already-blocked or unknown key is a safe no-op (Client.Block).
func (r *Resolver) Forget(ctx context.Context, userID int64, secret string) {
	if r == nil || r.q == nil {
		return
	}
	// Read before clearing: the row is the only place the gateway id is written down. An
	// unreadable store stops the whole operation, since clearing anyway would leave a live
	// key nothing can name. The next refusal retries.
	stored, ok := r.read(ctx, userID)
	if !ok {
		log.Printf("llmkey: cannot read credential for user %d; leaving it in place", userID)
		return
	}

	err := r.q.ClearUserLLMKey(ctx, db.ClearUserLLMKeyParams{
		ID:     userID,
		LlmKey: pgconv.TextValid(secret),
	})
	if err != nil {
		log.Printf("llmkey: clear credential for user %d: %v", userID, err)
	}
	// Block only what the refusal was about: a concurrent call may have re-minted, and a
	// stale 401 must not revoke the new key.
	if stored.Secret != secret || stored.ID == "" {
		return
	}
	if err := r.gateway.Block(ctx, stored.ID); err != nil {
		log.Printf("llmkey: block refused credential: %v", err)
	}
}

// Revoke stops this account's credential from spending, without touching the row. It
// blocks rather than deletes, so the gateway keeps the cost history; the blocked key's
// numeric id maps to nobody once the account row is gone. The row is left for the deletion
// cascade. Nil-safe.
func (r *Resolver) Revoke(ctx context.Context, userID int64) error {
	if r == nil {
		return nil
	}
	// An unreadable store must fail here, unlike elsewhere: treating it as "no credential"
	// would report a deletion as successful with a live key still spending. Deleting the row
	// makes the id unrecoverable, so this is the last chance to revoke.
	stored, ok := r.read(ctx, userID)
	if !ok {
		return fmt.Errorf("%w: cannot read the credential to revoke", ErrUpstream)
	}
	if stored.ID == "" {
		return nil
	}
	return r.gateway.Block(ctx, stored.ID)
}

// revoke deletes a credential at the gateway, best-effort: the value is already abandoned,
// so a failure only warrants a log line.
func (r *Resolver) revoke(ctx context.Context, keyID string) {
	if err := r.gateway.Delete(ctx, keyID); err != nil {
		log.Printf("llmkey: revoke credential: %v", err)
	}
}
