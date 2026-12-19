# freehire API: a short guide for scripts and agents

freehire (https://freehire.me) is a free, open-source tech job aggregator. It reads postings from company career boards and other public sources and serves them over a public HTTP API. This file is the part of the [full API reference](https://freehire.me/docs/api) that a search client needs, generated from the same contract.

## Quickstart

Search open jobs with `GET https://freehire.me/api/v1/jobs/search`. Without a key or an account it is free for personal and non-commercial use only; a product needs an API plan.

```bash
curl -A "my-job-feed/1.0 (+https://example.com)" \
  "https://freehire.me/api/v1/jobs/search?work_mode=remote&category=backend&limit=5"
```

The same request with the Python standard library:

```python
import json, urllib.parse, urllib.request

query = urllib.parse.urlencode({"work_mode": "remote", "category": "backend", "limit": 5})
request = urllib.request.Request(
    "https://freehire.me/api/v1/jobs/search?" + query,
    headers={"User-Agent": "my-job-feed/1.0 (+https://example.com)"},
)
with urllib.request.urlopen(request, timeout=30) as response:
    page = json.load(response)
for job in page["data"]:
    link = job.get("apply_url") or "https://freehire.me/jobs/" + job["public_slug"]
    print(job["title"], "|", job["company"], "|", link)
```

An example response, cut to one hit and the fields most clients read:

```json
{
  "data": [
    {
      "public_slug": "senior-backend-engineer-acme-1a2b",
      "title": "Senior Backend Engineer",
      "company": "Acme",
      "location": "United States",
      "countries": ["us"],
      "work_mode": "remote",
      "category": "backend",
      "skills": ["go", "kafka", "postgresql"],
      "url": "",
      "apply_url": "https://freehire.me/api/v1/go/senior-backend-engineer-acme-1a2b?src=web",
      "description": "<p>We are hiring a backend engineer to",
      "enrichment": {
        "employment_type": "full_time",
        "salary_min": 180000,
        "salary_max": 230000,
        "salary_currency": "USD",
        "salary_period": "year",
        "seniority": "senior"
      },
      "posted_at": "2026-12-17T09:00:00Z",
      "reality": { "class": "fresh", "age_days": 1, "repost_count": 1, "mass_posting_count": 1, "fake_freshness": false }
    }
  ],
  "meta": { "total": 6012, "limit": 5, "offset": 0 }
}
```

## Before you write the client

- **Filter on `/jobs/search`, not `/jobs`.** `GET /jobs` is a newest-first list that reads only `limit` and `offset`, and names any filter sent to it in `meta.ignored_params`.
- **Take filter names and values from Filtering jobs, below.** Open vocabularies such as skills, countries and cities come from `GET /jobs/facets`, with live counts.
- **Check `meta`.** An unknown parameter is ignored and listed in `meta.ignored_params`. An unknown value of a closed vocabulary matches nothing and is listed in `meta.ignored_values`. Unchecked, both look like real results.
- **`apply_url` is a freehire redirect** that counts the click and forwards to the employer's page, and `url` is empty whenever it is set. Adzuna postings are the exception: they keep `url` and `source_url` for attribution, and Adzuna's own page is `source_url` when present, otherwise `url`. A posting that takes applications on freehire itself has no `apply_url`: link to its page, `https://freehire.me/jobs/{public_slug}`. The employer's own links come from `GET /data/jobs/search` and `GET /data/jobs/{slug}` on the API and Data plans.
- **`description` in a search hit is a preview,** the first 1,000 characters of the posting's HTML. `GET /agent/jobs/search` takes the same parameters and returns full descriptions, as Markdown with `description_format=markdown` or plain text with `text`. `GET /jobs/{slug}` returns one posting in full.
- **Salary, seniority and employment type** are in `enrichment`. A field the posting does not state is left out, not set to null.
- **No key means personal and non-commercial use.** Showing or storing the postings in a product you offer to others needs an API or Data plan and a full-access key, sent as `Authorization: Bearer <key>`. Limits and terms are under API plans, below; current prices are at https://freehire.me/pricing.
- **Send a `User-Agent` that names your project,** like `acme/job-sync/1.4 (+https://github.com/acme/job-sync)`, as the examples above do.

Ready-made clients: the MCP server, hosted at https://freehire.me/api/v1/mcp with OAuth sign-in or run locally with `npx -y freehire-mcp` and an API key (setup: https://freehire.me/mcp), and the CLI (https://freehire.me/cli). The machine-readable schema is https://freehire.me/openapi.yaml.
