package boardcatalog

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/strelov1/freehire/internal/platform/json"

	"github.com/strelov1/freehire/internal/dict/normalize"
	"github.com/strelov1/freehire/internal/ingest/sources"
	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/externalid"
	"github.com/strelov1/freehire/internal/platform/pgconv"
	"github.com/strelov1/freehire/internal/platform/pgerr"
)

// ErrDuplicateBoard is a candidate colliding, on (provider, board, region), with an
// existing pending or active row — boards_identity_key. A rejected or retired row does
// not occupy the identity, so a corrected resubmission after a validation failure or a
// re-added board after retirement is never blocked by it.
var ErrDuplicateBoard = errors.New("boardcatalog: board already exists")

// ErrRepeatedBoard is a candidate that lists only postings live boards of its tenant already list
// (sources.BoardRepeater). Crawling it would store each of them a second time.
var ErrRepeatedBoard = errors.New("boardcatalog: live boards already list every posting of this one")

// Repository is the boards-table persistence contract, expressed in package domain
// types. It does not validate — see Insert, which validates and then calls InsertRow.
type Repository interface {
	// InsertRow persists a candidate at the given status (StatusRejected carries
	// rejectedReason; every other status ignores it). A collision with an existing
	// pending/active row of the same identity returns ErrDuplicateBoard.
	InsertRow(ctx context.Context, in InsertInput, status Status, rejectedReason string) (Board, error)
	// Activate flips a pending board to active on its first successful crawl. A board
	// that is already active, retired, rejected, or does not exist is left untouched
	// (found=false) — the caller need not check first.
	Activate(ctx context.Context, provider, board, region string) (found bool, err error)
	// Retire marks a live (pending or active) board retired without deleting its row, and
	// closes the open postings it leaves behind. On a board that is already retired it
	// closes whatever that earlier retirement left open; see Retirement.
	Retire(ctx context.Context, provider, board, region string) (Retirement, error)
	// ListActiveForProvider returns the boards cmd/ingest crawls for one provider:
	// pending and active.
	ListActiveForProvider(ctx context.Context, provider string) ([]Board, error)
	// ListBySubmitter returns one user's crowdsourced boards, newest first.
	ListBySubmitter(ctx context.Context, submittedBy int64) ([]Board, error)
}

// Inserter is the only way a board enters the catalog: it validates, normalizes, refuses
// a duplicate, and persists.
//
// It holds one provider's live boards, read once and then kept current by adding
// every board it writes. That is not only about the query count — though it is the
// difference between one read per RUN and one per row, which matters because a harvest
// inserts thousands against a provider with thousands of live boards (paylocity carries
// ~9.5k). It is also what makes a bulk run CORRECT: two spellings of one board inside a
// single seed collide on the second, which a set read once and never updated would miss.
//
// Its lifetime is one run or one request. A longer-lived Inserter would go stale against
// other writers — and the identity index is the backstop for that race either way, since
// it is enforced in the database and this is not.
type Inserter struct {
	repo     Repository
	registry map[string]sources.Source
	// live maps provider → the sources.BoardDedupeKey of every board known live → its board id.
	live map[string]map[string]string
}

// NewInserter constructs an Inserter over a repository and the adapter registry.
func NewInserter(repo Repository, registry map[string]sources.Source) *Inserter {
	return &Inserter{repo: repo, registry: registry, live: map[string]map[string]string{}}
}

// Insert validates the candidate and persists it: StatusRejected with the validation
// error as reason when invalid, else wantStatus (StatusPending for a crowdsourced
// submission or a harvested board, StatusActive for a curator addition via
// cmd/add-board).
//
// It never surfaces a validation failure as an error — an invalid candidate is STORED as
// rejected, so the submitter is told why instead of the row silently not existing. Only
// ErrDuplicateBoard (a collision with an existing pending/active row), ErrRepeatedBoard or a
// genuine persistence error come back as errors, so a caller that cares must check
// b.Status == StatusRejected.
//
// The stored company is not always in.Company: a board that was retired before returns under the
// company it was retired with (the InsertBoard query says why).
func (i *Inserter) Insert(ctx context.Context, in InsertInput, wantStatus Status) (Board, error) {
	// A board id never legitimately carries surrounding whitespace, and one that does is
	// a board that 404s: the adapters paste it into a URL and the pipeline namespaces
	// external_id with the literal string. It also hides a duplicate from both checks
	// below — a harvested UKG board once arrived with a trailing space and so did not
	// collide with the same board already listed.
	in.Board = strings.TrimSpace(in.Board)
	// Stored as the board's postings will carry it (job.New decodes theirs): RenameBoardJobs finds
	// them by this name.
	in.Company = normalize.DecodeText(in.Company)

	// A platform that can vouch for a board id (Oracle: the site must be one the tenant lists)
	// canonicalises it first, so the spelling compared below is the one a crawl will store. A
	// refusal is kept for after the duplicate check, like a Validate failure.
	var refused error
	if c, ok := i.registry[in.Provider].(sources.BoardCanonicalizer); ok && in.Board != "" {
		if canon, err := c.CanonicalBoard(ctx, in.Board); err != nil {
			refused = err
		} else {
			in.Board = canon
		}
	}

	// The duplicate check runs BEFORE validation: a spelling that is only valid as another
	// board's second name (Njoyn's generic clients host) is a duplicate when that board is
	// live, and rejected only when it is not.
	key, keyed := sources.BoardDedupeKey(sources.CompanyEntry{
		Provider: in.Provider, Board: in.Board, Region: in.Region,
	})
	// A boardless entry has no tenant id and is never a duplicate of anything.
	var live map[string]string
	if keyed {
		var err error
		if live, err = i.liveBoards(ctx, in.Provider); err != nil {
			return Board{}, err
		}
		if _, ok := live[key]; ok {
			return Board{}, ErrDuplicateBoard
		}
	}
	if refused != nil {
		return i.repo.InsertRow(ctx, in, StatusRejected, refused.Error())
	}
	if err := Validate(in, i.registry); err != nil {
		return i.repo.InsertRow(ctx, in, StatusRejected, err.Error())
	}
	on, err := i.RepeatedOn(ctx, sources.CompanyEntry{Provider: in.Provider, Board: in.Board, Region: in.Region})
	if err != nil {
		return Board{}, err
	}
	if len(on) > 0 {
		return Board{}, fmt.Errorf("%w: %s", ErrRepeatedBoard, strings.Join(on, ", "))
	}

	b, err := i.repo.InsertRow(ctx, in, wantStatus, "")
	if err != nil {
		return Board{}, err
	}
	if keyed && b.Status != StatusRejected {
		live[key] = in.Board
	}
	return b, nil
}

// RepeatedOn returns the live boards that together already list what e's board lists, and none when
// that board is live itself or its platform keeps no such copies (sources.BoardRepeater).
func (i *Inserter) RepeatedOn(ctx context.Context, e sources.CompanyEntry) ([]string, error) {
	r, ok := i.registry[e.Provider].(sources.BoardRepeater)
	if !ok {
		return nil, nil
	}
	live, err := i.liveBoards(ctx, e.Provider)
	if err != nil {
		return nil, err
	}
	if key, ok := sources.BoardDedupeKey(e); ok && live[key] != "" {
		return nil, nil
	}
	return r.RepeatedOn(ctx, e.Board, slices.Sorted(maps.Values(live))), nil
}

// liveBoards returns the provider's live boards by their folded key, reading the catalog the
// first time it is asked about that provider.
//
// The fold is what the unique index cannot express, because the fold is Go and the index
// is SQL: iCIMS writes one board as both a slug and a host, Dayforce names one site once
// per culture, Gusto resolves two employer slugs to one uuid, UKG Ready serves one tenant
// from several pod hosts. See sources.BoardDedupeKey for what a second spelling costs —
// a false-close, not just a wasted crawl.
func (i *Inserter) liveBoards(ctx context.Context, provider string) (map[string]string, error) {
	if live, ok := i.live[provider]; ok {
		return live, nil
	}
	boards, err := i.repo.ListActiveForProvider(ctx, provider)
	if err != nil {
		return nil, err
	}
	live := make(map[string]string, len(boards))
	for _, b := range boards {
		if k, ok := sources.BoardDedupeKey(b.CompanyEntry()); ok {
			live[k] = b.Board
		}
	}
	i.live[provider] = live
	return live, nil
}

// Compile-time proof that QueriesRepository satisfies Repository.
var _ Repository = (*QueriesRepository)(nil)

// QueriesRepository is the production Repository backed by sqlc-generated *db.Queries.
type QueriesRepository struct {
	q *db.Queries
}

// NewQueriesRepository constructs a QueriesRepository.
func NewQueriesRepository(q *db.Queries) *QueriesRepository {
	return &QueriesRepository{q: q}
}

func (r *QueriesRepository) InsertRow(ctx context.Context, in InsertInput, status Status, rejectedReason string) (Board, error) {
	tenants := []byte("{}")
	if in.Tenants != nil {
		var err error
		if tenants, err = json.Marshal(in.Tenants); err != nil {
			return Board{}, err
		}
	}
	activatedAt := pgtype.Timestamptz{}
	if status == StatusActive {
		activatedAt = pgconv.Instant(time.Now())
	}
	surface := in.Surface
	if surface == "" {
		surface = "curator"
	}
	row, err := r.q.InsertBoard(ctx, db.InsertBoardParams{
		Provider:       in.Provider,
		Board:          in.Board,
		Region:         in.Region,
		Company:        in.Company,
		Hub:            in.Hub,
		Tenants:        tenants,
		URL:            pgconv.Text(in.URL),
		Status:         string(status),
		SubmittedBy:    pgconv.Int8(in.SubmittedBy),
		Surface:        surface,
		RejectedReason: pgconv.Text(rejectedReason),
		ActivatedAt:    activatedAt,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) || pgerr.IsUniqueViolation(err) {
			return Board{}, ErrDuplicateBoard
		}
		return Board{}, err
	}
	return fromRow(row)
}

func (r *QueriesRepository) Activate(ctx context.Context, provider, board, region string) (bool, error) {
	n, err := r.q.ActivateBoard(ctx, db.ActivateBoardParams{Provider: provider, Lower: board, Region: region})
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

// Retirement is what Retire did.
type Retirement struct {
	// Retired is true when a live board was retired by this call.
	Retired bool
	// AlreadyRetired is true when no live board matched but a retired one did.
	AlreadyRetired bool
	// Closed counts the board's open postings this call closed.
	Closed int64
}

func (r *QueriesRepository) Retire(ctx context.Context, provider, board, region string) (Retirement, error) {
	var out Retirement
	n, err := r.q.RetireBoard(ctx, db.RetireBoardParams{Provider: provider, Lower: board, Region: region})
	if err != nil {
		return out, err
	}
	out.Retired = n > 0
	if out.Retired {
		// A retired board is never crawled again, so its board_health row could never clear
		// the normal way (a successful crawl) — left in place it shows as permanently
		// unhealthy on the public /status page.
		if _, err := r.q.DeleteBoardHealth(ctx, db.DeleteBoardHealthParams{Provider: provider, Board: board, Region: region}); err != nil {
			return out, err
		}
	}

	// Deleting that row also removes the only evidence the chronic-board safety net closes
	// from, so the board's open postings are closed here or never (CloseRetiredBoardJobs).
	// The close keys on the stored spelling, which the postings were namespaced with.
	stored, err := r.q.GetRetiredBoardName(ctx, db.GetRetiredBoardNameParams{Provider: provider, Lower: board, Region: region})
	if errors.Is(err, pgx.ErrNoRows) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	out.AlreadyRetired = !out.Retired
	out.Closed, err = r.q.CloseRetiredBoardJobs(ctx, db.CloseRetiredBoardJobsParams{
		Source:       provider,
		BoardPattern: externalid.BoardPattern(stored),
		Board:        stored,
		Region:       region,
	})
	return out, err
}

func (r *QueriesRepository) ListActiveForProvider(ctx context.Context, provider string) ([]Board, error) {
	rows, err := r.q.ListActiveBoardsForProvider(ctx, provider)
	if err != nil {
		return nil, err
	}
	return fromRows(rows)
}

// Entry returns the crawl entry for one board — what a link import hands the adapter so it
// builds the posting a crawl of that board would. found=false when the catalogue has no
// such board. It satisfies linksource.BoardCatalog.
//
// A board the catalogue holds under another spelling of the same identity (sources.BoardDedupeKey:
// an iCIMS slug for its host, a Njoyn link on the generic clients host for the client's own)
// answers as that live board, so a link import writes its posting under the board a crawl
// stores it under rather than minting a second namespace for it.
func (r *QueriesRepository) Entry(ctx context.Context, provider, board string) (sources.CompanyEntry, bool, error) {
	row, err := r.q.GetBoardForResolve(ctx, db.GetBoardForResolveParams{Provider: provider, Board: board})
	return r.resolvedBoardEntry(ctx, provider, board, nil, row, err)
}

// EntryForRegion retains the exact catalogue identity for ATS API residencies.
func (r *QueriesRepository) EntryForRegion(ctx context.Context, provider, board, region string) (sources.CompanyEntry, bool, error) {
	row, err := r.q.GetBoardForResolve(ctx, db.GetBoardForResolveParams{Provider: provider, Board: board, Region: pgconv.TextValid(region)})
	return r.resolvedBoardEntry(ctx, provider, board, &region, row, err)
}

// region nil matches a live spelling in any region; set, only in that one.
func (r *QueriesRepository) resolvedBoardEntry(ctx context.Context, provider, board string, region *string, row db.Board, err error) (sources.CompanyEntry, bool, error) {
	if errors.Is(err, pgx.ErrNoRows) {
		return r.liveSpelling(ctx, provider, board, region)
	}
	if err != nil {
		return sources.CompanyEntry{}, false, err
	}
	b, err := fromRow(row)
	if err != nil {
		return sources.CompanyEntry{}, false, err
	}
	// A retired spelling answers only when no live board holds the same identity: once a
	// second name has been retired in favour of the board a crawl stores under (Njoyn's
	// clients/corp/21001 for cgi/corp/21001), a link by it must land on the live one.
	if b.Status == StatusRetired {
		if live, found, err := r.liveSpelling(ctx, provider, board, region); err != nil || found {
			return live, found, err
		}
	}
	return b.CompanyEntry(), true, nil
}

// liveSpelling finds the live board whose identity is board's under a different spelling.
func (r *QueriesRepository) liveSpelling(ctx context.Context, provider, board string, region *string) (sources.CompanyEntry, bool, error) {
	want, ok := sources.BoardDedupeKey(sources.CompanyEntry{Provider: provider, Board: board})
	if !ok {
		return sources.CompanyEntry{}, false, nil
	}
	live, err := r.ListActiveForProvider(ctx, provider)
	if err != nil {
		return sources.CompanyEntry{}, false, err
	}
	for _, b := range live {
		e := b.CompanyEntry()
		if region != nil && e.Region != *region {
			continue
		}
		if k, _ := sources.BoardDedupeKey(sources.CompanyEntry{Provider: provider, Board: e.Board}); k == want {
			return e, true, nil
		}
	}
	return sources.CompanyEntry{}, false, nil
}

func (r *QueriesRepository) ListBySubmitter(ctx context.Context, submittedBy int64) ([]Board, error) {
	rows, err := r.q.ListBoardsBySubmitter(ctx, pgconv.Int8(&submittedBy))
	if err != nil {
		return nil, err
	}
	return fromRows(rows)
}

func fromRows(rows []db.Board) ([]Board, error) {
	out := make([]Board, len(rows))
	for i, row := range rows {
		b, err := fromRow(row)
		if err != nil {
			return nil, err
		}
		out[i] = b
	}
	return out, nil
}

func fromRow(row db.Board) (Board, error) {
	var tenants map[string]string
	if len(row.Tenants) > 0 {
		if err := json.Unmarshal(row.Tenants, &tenants); err != nil {
			return Board{}, err
		}
	}
	return Board{
		ID:             row.ID,
		Provider:       row.Provider,
		Board:          row.Board,
		Region:         row.Region,
		Company:        row.Company,
		Hub:            row.Hub,
		Tenants:        tenants,
		URL:            pgconv.TextString(row.URL),
		Status:         Status(row.Status),
		SubmittedBy:    pgconv.Int8Ptr(row.SubmittedBy),
		Surface:        row.Surface,
		RejectedReason: pgconv.TextString(row.RejectedReason),
		CreatedAt:      row.CreatedAt.Time,
		ActivatedAt:    pgconv.TimePtr(row.ActivatedAt),
	}, nil
}
