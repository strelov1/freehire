# Aggregator adapters (`sources/aggregators`)

## Scope

The multi-employer feeds: job boards and public employment services that list postings from
many companies, so each posting names its own employer. Today: `adzuna`, `careerjet` and `jooble` (keyed search APIs),
`cerulean` (a public keyword search, board = keyword, region = location), `indeed` (a keyword search read through the crawl host's browser),
`eures` (the EU network, board = country), `jobnet` (Denmark), `jobroom` (Switzerland), `jobtech` (Sweden's JobSearch
stream), `nofluffjobs` (Poland), `teamlyzer` (Portugal), `startupmap` (European startups), `joveo` (a paid publisher feed, board = feed URL), `wantapply` (a keyed partner feed) and `worknew` (a Dutch contracting intermediary, a sitemap plus the job-details JSON its Softr pages load). The rest of the family (the Russian, BR
and PL boards) still lives in `sources` and moves here one PR at a time (#4586).

## Always true

- **Every adapter here carries `Aggregator()`**: it keeps the source in the source facet and
  in the cross-source dedup pass's aggregator set. `TestMovedAggregatorsKeepTheirRegistryStanding`
  in `sources` holds the registry to it.
- **How a removal is detected differs per adapter, and is declared by marker, not assumed by
  family**: `jobnet`, `jobroom`, `worknew`, `teamlyzer` and `startupmap` list their whole catalogue (`FullCatalog`; so does `wantapply`), `eures` reads each country
  board to its stated total (`FullBoardListing`), `jobtech` closes its own postings from its
  stream (`SelfClosing`), `adzuna` reads only the newest slice and leaves removals to
  `cmd/adzuna-liveness` (`LivenessProbed`, a 14-day `SweepGrace`), `indeed` (no probe can read a posting) closes on a 30-day `SweepGrace` and `cmd/liveness`'s age rule, `jooble` is bounded like adzuna but has no probe, so it takes no marker (only the 14-day
  `SweepGrace` and `cmd/liveness`'s age rule), `cerulean` is a bounded search whose gaps never close a posting (`ProbeClosing`, `LivenessProbed`; `cmd/liveness` reads each slug's explicit status), and `nofluffjobs` relies on the default sweep. Read the marker's doc comment in `sources/markers.go` before granting
  one to a new member.
- **Import `sources/kit` (and `applyform`) and nothing else of ingest**, the same rule as
  every family (`.golangci.yml`, rule `sources-families`).
- **`adzuna` is credential-gated**: `sources.All` registers it only with
  `ADZUNA_APP_ID`/`ADZUNA_APP_KEY` set (`registry_special.go`); the taxonomy registry always
  carries it.
- **`careerjet` is credential-gated** on `CAREERJET_API_KEY` and `CAREERJET_USER_IP` (the server's
  public egress IP, its required `user_ip`). Its urls are click-tracking links, so like `adzuna` it
  cannot be probed: a 14-day `SweepGrace`, and `cmd/liveness` age-expires it
  (`expireDespiteRegisteredPrefixes`; optional there, so a liveness host needs no credential).
- **`jooble` is credential-gated** on `JOOBLE_API_KEY`. Its `link` is a tracking URL with no probe: a 14-day `SweepGrace`, and `cmd/liveness` age-expires it (optional there, so a liveness host needs no key).
- **`wantapply` is credential-gated** on `WANTAPPLY_API_KEY`, and its feed's terms shape it: `FullCatalog` with a
  10-minute `SweepGrace`, a `MaxUnseen` that closes everything when the feed stops refreshing, no full descriptions, an untagged apply link.
- **`joveo` is a paid publisher feed**: its `url` carries Joveo's conversion tracking and must reach the
  visitor unmodified (`outboundurl.TagFor`). `FullCatalog`: the feed is the whole campaign.
- **`cerulean` requires a visible credit** linking each posting's original Cerulean listing (`CeruleanAttribution.svelte`, MCP `source_url`, OJCP `agent_notes`); Apply keeps FreeHire's counted redirect.
- Provider notes: [adzuna](../providers/adzuna.md), [cerulean](../providers/cerulean.md), [careerjet](../providers/careerjet.md), [indeed](../providers/indeed.md), [jooble](../providers/jooble.md), [jobnet](../providers/jobnet.md), [jobroom](../providers/jobroom.md), [joveo](../providers/joveo.md), [teamlyzer](../providers/teamlyzer.md), [startupmap](../providers/startupmap.md), [wantapply](../providers/wantapply.md), [worknew](../providers/worknew.md).
