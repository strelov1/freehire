// Command add-board adds, retires or renames a board catalog row by hand.
//
// It reports by default and writes only under --apply, like cmd/merge-companies. A curator-
// added board starts 'active' (already verified). Retiring sets status 'retired' instead of
// deleting the row and closes the board's open postings ('board_retired'); retiring an
// already-retired board closes whatever is still open.
//
// A crowdsourced board is seeded with a placeholder company from the board slug
// (boardcatalog.PlaceholderCompany); --rename replaces it with the real name.
//
// Usage:
//
//	go run ./cmd/add-board --provider=greenhouse --board=acme --company="Acme" [--apply]
//	go run ./cmd/add-board --retire --provider=greenhouse --board=acme [--apply]
//	go run ./cmd/add-board --rename --provider=greenhouse --board=acme --company="Acme, Inc." [--apply]
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"maps"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/strelov1/freehire/internal/dict/normalize"
	"github.com/strelov1/freehire/internal/ingest/boardcatalog"
	"github.com/strelov1/freehire/internal/ingest/sources"
	"github.com/strelov1/freehire/internal/platform/db"
	"github.com/strelov1/freehire/internal/platform/worker"
)

func main() { worker.Main(run) }

func run() int {
	apply := flag.Bool("apply", false, "actually write; without it the run only reports")
	retire := flag.Bool("retire", false, "retire an existing board instead of adding one")
	rename := flag.Bool("rename", false, "correct an existing board's company name instead of adding one")
	provider := flag.String("provider", "", "provider key (required)")
	board := flag.String("board", "", "board id (required unless the provider is boardless)")
	region := flag.String("region", "", "region, for a provider with regional hosts (optional)")
	company := flag.String("company", "", "company name (required when adding)")
	hub := flag.Bool("hub", false, "mark the board a community/agency hub (adding only)")
	tenantsFlag := flag.String("tenants", "", "comma-separated key:value pairs (adding only)")
	flag.Parse()

	if *provider == "" {
		log.Print("add-board: --provider is required")
		return 1
	}

	switch {
	case *retire:
		return runRetire(*provider, *board, *region, *apply)
	case *rename:
		if *company == "" {
			log.Print("add-board: --company is required with --rename")
			return 1
		}
		return runRename(*provider, *board, *region, *company, *apply)
	default:
		return runAdd(*provider, *board, *region, *company, *hub, *tenantsFlag, *apply)
	}
}

// withDB opens the database (worker.Bootstrap, i.e. DATABASE_URL), runs action and closes the
// connection.
func withDB(action func(ctx context.Context, pool *pgxpool.Pool) int) int {
	ctx, _, pool, cleanup, err := worker.Bootstrap(context.Background())
	if err != nil {
		log.Printf("database: %v", err)
		return 1
	}
	defer cleanup()
	return action(ctx, pool)
}

// runAdd reports the candidate and, under apply, delegates to addBoard. Split so tests can
// call addBoard against a throwaway database.
func runAdd(provider, board, region, company string, hub bool, tenantsFlag string, apply bool) int {
	if company == "" {
		log.Print("add-board: --company is required when adding")
		return 1
	}
	tenants, err := parseTenants(tenantsFlag)
	if err != nil {
		log.Printf("add-board: %v", err)
		return 1
	}
	in := boardcatalog.InsertInput{Provider: provider, Board: board, Region: region, Company: company, Hub: hub, Tenants: tenants}

	// Every known provider (Taxonomy), overlaid with the client-bearing adapters so a provider
	// that checks the board against its platform (Oracle's site list) can: All alone drops a
	// credential-gated provider whose key this host lacks, which would refuse a valid board.
	registry := sources.Taxonomy()
	maps.Copy(registry, sources.All(sources.NewClient()))
	if err := boardcatalog.Validate(in, registry); err != nil {
		log.Printf("add-board: invalid: %v", err)
		return 1
	}
	// The platform check Insert runs, previewed on a dry run so it states what --apply would store.
	// Under --apply Insert runs it itself and keeps a refusal as a rejected row.
	if c, ok := registry[provider].(sources.BoardCanonicalizer); ok && !apply {
		canon, err := c.CanonicalBoard(context.Background(), strings.TrimSpace(board))
		if err != nil {
			log.Printf("add-board: refused: %v", err)
			return 1
		}
		board = canon
	}
	log.Printf("add-board: would add provider=%s board=%s region=%q company=%q status=active",
		provider, board, region, company)
	if !apply {
		log.Print("add-board: dry run, nothing written. Re-run with --apply to add.")
		return 0
	}
	return withDB(func(ctx context.Context, pool *pgxpool.Pool) int { return addBoard(ctx, pool, in, registry) })
}

func addBoard(ctx context.Context, pool *pgxpool.Pool, in boardcatalog.InsertInput, registry map[string]sources.Source) int {
	repo := boardcatalog.NewQueriesRepository(db.New(pool))
	b, err := boardcatalog.NewInserter(repo, registry).Insert(ctx, in, boardcatalog.StatusActive)
	if err != nil {
		if errors.Is(err, boardcatalog.ErrDuplicateBoard) {
			log.Printf("add-board: %s/%s already exists (pending or active) — nothing written", in.Provider, in.Board)
			return 1
		}
		log.Printf("add-board: insert: %v", err)
		return 1
	}
	// A platform refusal (Oracle: a site the tenant does not list) is stored, not returned as an error.
	if b.Status == boardcatalog.StatusRejected {
		log.Printf("add-board: rejected id=%d provider=%s board=%s: %s", b.ID, b.Provider, b.Board, b.RejectedReason)
		return 1
	}
	log.Printf("add-board: added id=%d provider=%s board=%s company=%q status=%s", b.ID, b.Provider, b.Board, b.Company, b.Status)
	if b.Company != normalize.DecodeText(in.Company) {
		log.Printf("add-board: the board returns under the company it was retired with, %q, not %q; --rename changes it with its postings", b.Company, in.Company)
	}
	return 0
}

// runRetire mirrors runAdd's split: it reports, then under apply delegates to
// retireBoard over a real database connection.
func runRetire(provider, board, region string, apply bool) int {
	log.Printf("add-board: would retire provider=%s board=%s region=%q and close its open postings", provider, board, region)
	if !apply {
		log.Print("add-board: dry run, nothing written. Re-run with --apply to retire.")
		return 0
	}
	return withDB(func(ctx context.Context, pool *pgxpool.Pool) int {
		return retireBoard(ctx, pool, provider, board, region)
	})
}

// runRename mirrors runAdd/runRetire's split: it reports, then under apply delegates to
// renameBoard over a real database connection.
func runRename(provider, board, region, company string, apply bool) int {
	log.Printf("add-board: would rename provider=%s board=%s region=%q to company=%q and move its stored jobs (open and closed) off the board's current company name", provider, board, region, company)
	if !apply {
		log.Print("add-board: dry run, nothing written. Re-run with --apply to rename.")
		return 0
	}
	return withDB(func(ctx context.Context, pool *pgxpool.Pool) int {
		return renameBoard(ctx, pool, provider, board, region, company)
	})
}

// errAmbiguousRegion refuses a rename whose board name is live in another region as well.
var errAmbiguousRegion = errors.New("board live in another region")

// renameBoard renames the live board AND moves its stored jobs (open and closed) off the old
// company in one transaction, as cmd/backfill-company-names does for a placeholder: a crawl
// only rewrites a posting that changed, so the board row alone would leave them on the old
// name. The companies catalogue is reconciled for the touched slugs in the same transaction.
func renameBoard(ctx context.Context, pool *pgxpool.Pool, provider, board, region, company string) int {
	queries := db.New(pool)
	var (
		slug     string
		oldSlugs []string
		oldName  string
	)
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		q := queries.WithTx(tx)
		row, err := q.GetLiveBoardCompany(ctx, db.GetLiveBoardCompanyParams{Provider: provider, Board: board, Region: region})
		if err != nil {
			return err
		}
		if row.SiblingRegions > 0 {
			return errAmbiguousRegion
		}
		oldName = row.Company
		slug, oldSlugs, err = boardcatalog.RenameBoardJobs(ctx, q,
			// The old page redirects only when the old name is the board's address. Any other name,
			// a short board id ("nix") included, may be a real employer's, whose postings an alias
			// would re-key.
			boardcatalog.BoardRename{Provider: provider, Board: row.Board, OldName: row.Company, Name: company,
				AliasOldSlug: strings.EqualFold(row.Company, row.Board) && strings.ContainsAny(row.Board, "./")},
			func(ctx context.Context) (int64, error) {
				return q.UpdateBoardCompany(ctx, db.UpdateBoardCompanyParams{Provider: provider, Board: board, Region: region, Company: company})
			})
		if err != nil || len(oldSlugs) == 0 {
			return err
		}
		// Reconciled inside the transaction: after a commit a retry would read the NEW name as
		// the old one and never find the slugs these jobs left, stranding their companies rows.
		if _, err := q.SyncCompaniesForSlugs(ctx, []string{slug}); err != nil {
			return fmt.Errorf("sync companies: %w", err)
		}
		if _, err := q.DeleteOrphanCompaniesForSlugs(ctx, oldSlugs); err != nil {
			return fmt.Errorf("delete orphan companies: %w", err)
		}
		return nil
	})
	if errors.Is(err, errAmbiguousRegion) {
		log.Printf("add-board: provider=%s board=%s is live in another region too; its postings cannot be told apart by region, so nothing was renamed",
			provider, board)
		return 1
	}
	if errors.Is(err, pgx.ErrNoRows) {
		log.Printf("add-board: no live (pending/active) board matches provider=%s board=%s region=%q — nothing renamed",
			provider, board, region)
		return 1
	}
	if err != nil {
		log.Printf("add-board: rename: %v", err)
		return 1
	}
	log.Printf("add-board: renamed provider=%s board=%s region=%q from company=%q to %q, moved jobs off %d old slug(s)",
		provider, board, region, oldName, company, len(oldSlugs))
	return 0
}

func retireBoard(ctx context.Context, pool *pgxpool.Pool, provider, board, region string) int {
	repo := boardcatalog.NewQueriesRepository(db.New(pool))
	got, err := repo.Retire(ctx, provider, board, region)
	if err != nil {
		log.Printf("add-board: retire: %v", err)
		return 1
	}
	switch {
	case got.Retired:
		log.Printf("add-board: retired provider=%s board=%s region=%q, closed %d open postings",
			provider, board, region, got.Closed)
	case got.AlreadyRetired:
		log.Printf("add-board: provider=%s board=%s region=%q was already retired, closed %d open postings it left behind",
			provider, board, region, got.Closed)
	default:
		log.Printf("add-board: no board matches provider=%s board=%s region=%q — nothing retired",
			provider, board, region)
		return 1
	}
	return 0
}
