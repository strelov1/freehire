# Certifications

The `/certifications` list, one certification's page and its "See the jobs" link, filled by
`cmd/ingest-certifications` from the repository's list and the live Microsoft Learn catalog.

## Sub-features

Search and filters in the URL, demand and name order, the job count and its link, no count
without a verified phrase, sitemap, menu and footer links.

## How to get to it (user POV)

Menu or footer, "Certifications".

## Driving it with Playwright

Bring the stack up with `VERIFY_SEED_MODE=live VERIFY_SEED_BOARD=guidepointsecurity` (a board
whose postings name certifications), then fill the table:

```bash
eval "$(.agents/skills/verify-freehire/stack.sh env)"
# The stack's Meilisearch listens two ports above its API.
MEILI_URL="http://localhost:$((${VERIFY_API_URL##*:} + 2))" \
  MEILI_MASTER_KEY="$(cat "$VERIFY_STATE/meili-key")" \
  go run ./cmd/ingest-certifications
```

Check that a page's number equals the total of `/jobs` opened by its link.

## Gotchas

- `stack.sh env` exports no search variables; without the two above every count fails.
- `/jobs` shows the phrase without its quotes in the search box; the URL keeps them.
- Menu entries have the role `menuitem`; `getByRole('link', …)` finds the footer's.
