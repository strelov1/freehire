# Daily aggregator ATS harvest

The operator host runs `freehire-harvest-aggregators.timer` daily at 05:00
`America/Sao_Paulo`. Its orchestration script and units belong to **freehire-ops**:
`scripts/host2/harvest_aggregators.py`, `harvest_store.py`, and
`provision/host2/systemd/freehire-harvest-aggregators.{service,timer}`.
The host runbook is `provision/host2/harvest-aggregators.md` there.

`cmd/harvest-inventory` is a network-free JSON-lines filter. It reads stored public
aggregator jobs and emits candidate ATS boards using the application's taxonomy,
URL recognizer and board identity folding. `-sources` emits the current aggregator
provider names; `-boards` folds catalogue rows into the same deduplication keys.
It carries an exact posting ID (`expect_id`, from `atsboard.PostingID`) for a recognized
board URL whose path starts with Ashby or Lever `/<board>/<uuid>` or Greenhouse
`/<board>/jobs/<number>` (later segments such as `/apply` are fine), or a Greenhouse
board URL with a numeric `token` query parameter. Any other recognized shape (a
Greenhouse API path, `gh_jid`) yields no `expect_id`; such a candidate is checked by
board and company name alone. A URL the recognizer declines, such as a Greenhouse
embed URL, emits no candidate at all.
A board on an EU Lever (`jobs.eu.lever.co`, `api.eu.lever.co`) or MokaHR R1
(`hire-r1.mokahr.com`) host is emitted with its `region` (`eu`, `r1`), keyed apart from
the default-region board of the same slug; the harvest passes it to
`harvest-boards -region <region>`, which probes that region's hosts, dedups against that
region's boards and stores the board with its region. `-region` needs a seed file, since
discovery sweeps default-region hosts only. Other regional hosts (a Personio `.de`
board, for one) are not detected and pass through as default-region candidates.
It needs no database or paid AI credentials.

Discovery reads the local PostgreSQL standby on operator and refuses a primary
or a replay timestamp more than an hour old while the replay LSN is behind
primary. An idle but caught-up standby is accepted. Daily scans read newly created open,
non-private postings with a one-day overlap and persisted timestamp/ID cursors and upper windows.
A complete scan runs at least weekly; its ID cursor resumes across bounded runs.
This weekly pass also finds links added to older descriptions. Changed older
postings are not guaranteed to be discovered the same day.

A local SQLite queue persists candidates before discovery checkpoints advance.
Known pending/active boards are removed before probing. At most 100 due candidates
are checked per run, with three attempts total and delays of one and two days.
Repeated discovery does not reset the retry budget. Exhausted candidates remain
in the queue for inspection; they are not inserted or automatically resurrected.

Only `harvest-boards --apply` writes boards, through `boardcatalog.Insert`, at
`pending`. Each probe has a 45-second deadline and the child process a 75-second
limit. A fresh primary catalogue read verifies each successful insertion, rather
than trusting a zero exit or log text. Umantis checks one listing page instead
of hydrating every posting. The identity gate checks `expect_id` against the
board's live postings when the prober can list them. When it cannot (no ID, a
prober that cannot list postings, a failed or empty listing), it falls back to the
company name. A missing name on either side passes, so an inserted board was
not necessarily matched by posting ID. A listing that runs out of the probe
deadline fails the probe instead of falling back.

The run has a 45-minute budget. Daily and weekly scan slices have 15-minute
budgets; discovered candidates and the weekly cursor survive interruption.
A scan/probe failure yields a nonzero service exit and an explicit report.
Reports and per-board logs live under `/var/lib/freehire/harvest/runs/` for 30 days;
`latest.json` is the latest completed report. Queue state is retained separately.
Aggregate metrics are written to the node exporter textfile collector.

Binaries are deployed together under `/opt/freehire/libexec/harvest/current`;
the script resolves the version directory at startup so an update cannot mix
recognizer and prober versions. Rebuild both when adapters or recognition change.
`release.sh` does not update these separately deployed tools.
