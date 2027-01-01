-- name: InsertBoard :one
-- Insert a board row. Callers that pass status='active' also pass a non-null
-- activated_at (a curator addition via cmd/add-board); every other caller passes NULL,
-- for both status='pending' and status='rejected'. A collision with an existing
-- 'pending'/'active' row on (provider, lower(board), region) — boards_identity_key — returns no row without aborting the caller's
-- transaction; the repository maps that to a duplicate-board error.
-- A board that returns after retirement keeps the company it was retired under, unless that is
-- only its own address: its stored postings carry that name and a crawl does not rewrite them, so
-- a second name would split the employer over two pages.
INSERT INTO boards (provider, board, region, company, hub, tenants, url, status,
                     submitted_by, surface, rejected_reason, activated_at)
VALUES (sqlc.arg(provider), sqlc.arg(board), sqlc.arg(region),
        COALESCE((SELECT r.company FROM boards r
                  WHERE r.provider = sqlc.arg(provider) AND lower(r.board) = lower(sqlc.arg(board))
                    AND r.region = sqlc.arg(region) AND r.status = 'retired'
                    AND lower(r.company) <> lower(r.board)
                  ORDER BY r.id DESC LIMIT 1), sqlc.arg(company)::text),
        sqlc.arg(hub), sqlc.arg(tenants), sqlc.arg(url), sqlc.arg(status),
        sqlc.arg(submitted_by), sqlc.arg(surface), sqlc.arg(rejected_reason),
        sqlc.arg(activated_at))
ON CONFLICT (provider, lower(board), region) WHERE status IN ('pending', 'active') DO NOTHING
RETURNING *;

-- name: ActivateBoard :execrows
-- Flip a board's first successful crawl from pending to active. A no-op (0 rows) when
-- the board is already active or does not exist, so the caller need not check first.
UPDATE boards
SET status = 'active', activated_at = now()
WHERE provider = $1 AND lower(board) = lower($2) AND region = $3 AND status = 'pending';

-- name: RetireBoard :execrows
-- Retire a live (pending or active) board without deleting its row.
UPDATE boards
SET status = 'retired'
WHERE provider = $1 AND lower(board) = lower($2) AND region = $3
  AND status IN ('pending', 'active');

-- name: GetRetiredBoardName :one
-- The stored spelling of a retired board, matched case-insensitively like RetireBoard. The
-- spelling matters: postings are namespaced with it (externalid.Namespace), and LIKE is
-- case-sensitive, so a close scoped by what a curator typed would silently miss them.
-- Newest first, because retirement releases the identity and a board can be retired twice.
SELECT board FROM boards
WHERE provider = $1 AND lower(board) = lower($2) AND region = $3 AND status = 'retired'
ORDER BY id DESC
LIMIT 1;

-- name: ListActiveBoardsForProvider :many
-- The boards cmd/ingest crawls for one provider: pending (unproven, still crawled) and
-- active. Ordered by id for a stable crawl order across runs.
SELECT * FROM boards
WHERE provider = sqlc.arg(provider) AND status IN ('pending', 'active')
ORDER BY id;

-- name: GetBoardForResolve :one
-- The catalogue row a link import reads one board through (internal/ingest/linksource
-- ResolveOnBoard), so the adapter is handed the same entry a crawl of that board is — above
-- all its company, which most adapters copy onto every posting. A retired board still names
-- the employer of the postings crawled under it, so it answers too, after a live one;
-- 'rejected' never does, since no crawl ever read it. Case-insensitive like the identity key.
-- A region preserves the requested API residency when a provider shares a board slug across
-- regions; NULL takes any region.
SELECT * FROM boards
WHERE provider = sqlc.arg(provider) AND lower(board) = lower(sqlc.arg(board))
  AND (sqlc.narg(region)::text IS NULL OR region = sqlc.narg(region))
  AND status IN ('pending', 'active', 'retired')
ORDER BY status = 'retired', id DESC
LIMIT 1;

-- name: UpdateBoardCompany :execrows
-- Correct a board's company name — for a crowdsourced row seeded with
-- boardcatalog.PlaceholderCompany, once a curator knows the real one. Matches any status
-- (a placeholder is worth fixing whether the board is still pending or already active).
UPDATE boards
SET company = sqlc.arg(company)
WHERE provider = sqlc.arg(provider) AND lower(board) = lower(sqlc.arg(board))
  AND region = sqlc.arg(region) AND status IN ('pending', 'active');

-- name: GetLiveBoardCompany :one
-- The stored spelling and company of the live board UpdateBoardCompany would rename, so
-- cmd/add-board --rename can move that board's jobs off the old name too. sibling_regions
-- counts the same board name live in ANOTHER region: external_id carries no region, so while
-- one is live the two regions' postings cannot be told apart and the jobs move is refused,
-- as CloseRetiredBoardJobs refuses its close.
SELECT b.board, b.company,
    (SELECT count(*) FROM boards o
     WHERE o.provider = b.provider AND lower(o.board) = lower(b.board)
       AND o.region <> b.region AND o.status IN ('pending', 'active'))::bigint AS sibling_regions
FROM boards b
WHERE b.provider = sqlc.arg(provider) AND lower(b.board) = lower(sqlc.arg(board))
  AND b.region = sqlc.arg(region) AND b.status IN ('pending', 'active')
ORDER BY b.id DESC
LIMIT 1
FOR UPDATE OF b;

-- name: RenameSlugBoardCompany :execrows
-- Carry a display name cmd/backfill-company-names resolved back to the board it came
-- from. An adapter copies boards.company onto every posting and the job upsert writes
-- `company = EXCLUDED.company`, so a rename applied to jobs alone is undone by the
-- board's next crawl. Every region and status: a paused board that comes back must not
-- bring the slug with it. Also carries the second pass's names, for a board whose company was
-- its own board id (ListPlaceholderCompanyBoards). Guarded on the slug it replaces, so a name a curator set
-- (or a board whose row names a different company than its postings — see
-- boardcatalog/AGENTS.md) is left alone.
UPDATE boards
SET company = sqlc.arg(name)
WHERE provider = sqlc.arg(provider) AND lower(board) = lower(sqlc.arg(board))
  AND company = sqlc.arg(old_name);

-- name: ListPlaceholderCompanyBoards :many
-- Live boards whose company is still the board id itself — what a harvest writes when it
-- never resolved the tenant's display name, so the id (a host, "<host>/<site>", a GUID) becomes the
-- employer's public name on every posting. SuccessFactors hubs are excluded: their root careers
-- page names the hub, not the tenants behind its host. cmd/backfill-company-names resolves the real name
-- from the ATS by that exact id and writes it back through RenameSlugBoardCompany. Limited to
-- the providers that have a resolver, since a board no resolver can read is not work.
SELECT provider, board, company
FROM boards
WHERE provider = ANY(sqlc.arg(providers)::text[])
  AND status IN ('pending', 'active')
  AND lower(company) = lower(board)
  AND NOT (provider = 'successfactors' AND hub)
ORDER BY provider, id;

-- name: ListBoardsBySubmitter :many
-- One user's crowdsourced boards, newest first — half of the "my contributions" list
-- (board_submissions holds the other half, the unclassified-URL rows).
SELECT * FROM boards
WHERE submitted_by = sqlc.arg(submitted_by)
ORDER BY created_at DESC;

