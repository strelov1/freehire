package accounts

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/pgconv"
)

// QueriesCodeStore is the production CodeStore. The composite primary key
// (user_id, purpose) enforces at most one outstanding code.
type QueriesCodeStore struct {
	q    *db.Queries
	pool *pgxpool.Pool
}

// NewQueriesCodeStore constructs a QueriesCodeStore. The pool is required: without a real
// transaction the attempt limit's FOR UPDATE and the atomic "spend the code, write the
// password, bump token_version" silently do not hold.
func NewQueriesCodeStore(q *db.Queries, pool *pgxpool.Pool) *QueriesCodeStore {
	return &QueriesCodeStore{q: q, pool: pool}
}

var _ CodeStore = (*QueriesCodeStore)(nil)

// The pool is what makes a code flow transactional, and a constructor signature is the only
// place that can insist on it: the wrong construction compiles, runs and returns success.
//
// It was variadic until 2026-09-06, and this is not a hypothetical: a55cc537 is the commit
// that found BOTH production call sites — the server wiring and the integration-test helper
// — constructing the store without a pool. Begin then returned (nil, nil), so the FOR UPDATE
// read that bounds guessing to five attempts never took a lock, and "spend the code, write
// the password, bump token_version" was three unrelated statements. The service carried
// eight `if tx != nil` branches to make that legal, which is what stopped anything from
// failing. None of it ran in production for the life of that release.
var _ func(*db.Queries, *pgxpool.Pool) *QueriesCodeStore = NewQueriesCodeStore

// WithTx returns a transactional copy of QueriesCodeStore.
func (s *QueriesCodeStore) WithTx(tx pgx.Tx) CodeStore {
	return &QueriesCodeStore{
		q:    s.q.WithTx(tx),
		pool: s.pool,
	}
}

// Begin opens a new database transaction using the underlying pool.
func (s *QueriesCodeStore) Begin(ctx context.Context) (pgx.Tx, error) {
	return s.pool.Begin(ctx)
}

// UpsertCode issues or replaces the outstanding code. target is the change_email address,
// empty (stored NULL) otherwise.
func (s *QueriesCodeStore) UpsertCode(ctx context.Context, userID int64, purpose, codeHash, target string, expiresAt time.Time) error {
	return s.q.UpsertEmailCode(ctx, db.UpsertEmailCodeParams{
		UserID:      userID,
		Purpose:     purpose,
		CodeHash:    codeHash,
		ExpiresAt:   pgconv.Instant(expiresAt),
		TargetEmail: pgconv.Text(target),
	})
}

// GetEmailCodeForUpdate returns the outstanding code locked for update, or ErrNoCode when nothing is pending.
func (s *QueriesCodeStore) GetEmailCodeForUpdate(ctx context.Context, userID int64, purpose string) (StoredCode, error) {
	row, err := s.q.GetEmailCodeForUpdate(ctx, db.GetEmailCodeForUpdateParams{UserID: userID, Purpose: purpose})
	if errors.Is(err, pgx.ErrNoRows) {
		return StoredCode{}, ErrNoCode
	}
	if err != nil {
		return StoredCode{}, err
	}
	return StoredCode{
		Hash:      row.CodeHash,
		ExpiresAt: row.ExpiresAt.Time,
		Attempts:  row.Attempts,
		IssuedAt:  row.CreatedAt.Time,
		Target:    row.TargetEmail.String,
	}, nil
}

// BumpAttempts counts one failed guess and returns the new total.
func (s *QueriesCodeStore) BumpAttempts(ctx context.Context, userID int64, purpose string) (int32, error) {
	n, err := s.q.BumpEmailCodeAttempts(ctx, db.BumpEmailCodeAttemptsParams{UserID: userID, Purpose: purpose})
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrNoCode
	}
	return n, err
}

// DeleteCode consumes or burns the outstanding code. Idempotent.
func (s *QueriesCodeStore) DeleteCode(ctx context.Context, userID int64, purpose string) error {
	return s.q.DeleteEmailCode(ctx, db.DeleteEmailCodeParams{UserID: userID, Purpose: purpose})
}

// QueriesSignInCodeStore is the production SignInCodeStore, keyed by lowercased address.
type QueriesSignInCodeStore struct {
	q    *db.Queries
	pool *pgxpool.Pool
}

// NewQueriesSignInCodeStore constructs a QueriesSignInCodeStore. The pool is required for
// the same reason as NewQueriesCodeStore's.
func NewQueriesSignInCodeStore(q *db.Queries, pool *pgxpool.Pool) *QueriesSignInCodeStore {
	return &QueriesSignInCodeStore{q: q, pool: pool}
}

var _ SignInCodeStore = (*QueriesSignInCodeStore)(nil)

// WithTx returns a transactional copy.
func (s *QueriesSignInCodeStore) WithTx(tx pgx.Tx) SignInCodeStore {
	return &QueriesSignInCodeStore{q: s.q.WithTx(tx), pool: s.pool}
}

// Begin opens a transaction on the pool.
func (s *QueriesSignInCodeStore) Begin(ctx context.Context) (pgx.Tx, error) {
	return s.pool.Begin(ctx)
}

// SignInCodeForUpdate returns the address's code locked for update, or ErrNoCode.
func (s *QueriesSignInCodeStore) SignInCodeForUpdate(ctx context.Context, email string) (SignInCode, error) {
	row, err := s.q.GetSignInCodeForUpdate(ctx, email)
	if errors.Is(err, pgx.ErrNoRows) {
		return SignInCode{}, ErrNoCode
	}
	if err != nil {
		return SignInCode{}, err
	}
	return SignInCode{
		Hash:            row.CodeHash,
		ExpiresAt:       row.ExpiresAt.Time,
		Attempts:        row.Attempts,
		IssuedAt:        row.CreatedAt.Time,
		WindowStartedAt: row.WindowStartedAt.Time,
		WindowSends:     row.WindowSends,
	}, nil
}

// UpsertSignInCode issues or replaces the address's code.
func (s *QueriesSignInCodeStore) UpsertSignInCode(ctx context.Context, email, codeHash string, expiresAt, windowStartedAt time.Time, windowSends int32) error {
	return s.q.UpsertSignInCode(ctx, db.UpsertSignInCodeParams{
		Email:           email,
		CodeHash:        codeHash,
		ExpiresAt:       pgconv.Instant(expiresAt),
		WindowStartedAt: pgconv.Instant(windowStartedAt),
		WindowSends:     windowSends,
	})
}

// BumpSignInCodeAttempts counts one wrong guess.
func (s *QueriesSignInCodeStore) BumpSignInCodeAttempts(ctx context.Context, email string) error {
	_, err := s.q.BumpSignInCodeAttempts(ctx, email)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNoCode
	}
	return err
}

// LockAddress serializes the transaction's issue or spend against every other for the address.
func (s *QueriesSignInCodeStore) LockAddress(ctx context.Context, email string) error {
	return s.q.LockSignInAddress(ctx, email)
}

// SpendSignInCode burns the address's code, keeping the row's send limits.
func (s *QueriesSignInCodeStore) SpendSignInCode(ctx context.Context, email string) error {
	return s.q.SpendSignInCode(ctx, db.SpendSignInCodeParams{Email: email, Attempts: maxCodeAttempts})
}

// PurgeStaleSignInCodes drops rows whose code expired before `before`.
func (s *QueriesSignInCodeStore) PurgeStaleSignInCodes(ctx context.Context, before time.Time) error {
	return s.q.PurgeStaleSignInCodes(ctx, pgconv.Instant(before))
}
