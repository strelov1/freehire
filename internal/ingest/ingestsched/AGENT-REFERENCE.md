# Ingest scheduling

## Scope
What decides that a provider's crawl is due, how a due run is claimed exactly once, how a
stuck run is reclaimed, and how the fleet's concurrency is bounded. Replaces
`freehire-ops' provision/host2/gen-ingest-timers.sh` and the ~279 static systemd units it materialised.

## Always true

- **The ROSTER is `boards`. `ingest_schedule` is a set of OVERRIDES.** The eligible
  providers are the distinct `boards.provider` values holding a `pending`/`active` row.
  `ingest_schedule` is joined LEFT, and a provider with no row is scheduled on the defaults
  in `settings.go`. An INNER JOIN here would silently unschedule every unconfigured
  provider — which is the exact failure the table was built to remove, so
  `TestEligibleDefaultsAProviderWithNoOverrideRow` asserts it through real SQL rather than
  trusting the query text.
- **Not crawling a provider must be written down.** `enabled = false` requires a
  `btrim`-non-empty `disabled_reason`, enforced by a CHECK on the table rather than only by
  `cmd/schedule-board`, because psql is a writer too. "Nobody configured it" and "we decided
  not to crawl it" must never be the same state.
- **There is ONE spelling of a provider key.** The unit name is built from the same string
  that selects the boards. This is the structural form of the `habr_career` incident: its
  timer was named `habrcareer` after the FILE `sources/habrcareer.yml`, the adapter answers
  to `habr_career`, and once `cmd/ingest` took a provider name instead of a path the run
  matched zero boards and exited 0 — indistinguishable from a healthy empty provider, for a
  day, over 784 live postings.
- **`ValidateProviderKey` is a security boundary, not a tidiness check.** Board rows can
  originate from crowdsourced submissions, and the key becomes both an argv element and a
  systemd unit name. The SHAPE check (lower-case ASCII, digits, `_`, `-`) runs FIRST and
  independently of the registry, because the registry is data that changes while "this
  cannot be a unit name" is a property of the string. It is an allowlist — a denylist is a
  list of the attacks someone thought of. `@` and `%` are excluded alongside the shell
  metacharacters: they are systemd's instance separator and specifier prefix, and either
  would produce a unit naming a different run than intended. The gate runs twice, in
  `Scheduler.Tick` (so a bad key never gains run state) and in `SystemdLauncher.Launch` (the
  last point where refusing is still possible). Neither alone is enough.
- **`next_due_at` advances at CLAIM, to `now() + cadence`.** At claim rather than at finish,
  so a 40-minute crawl cannot halve its own frequency. From `now()` rather than from the
  missed due time, so a six-hour outage owes exactly ONE run per provider instead of six
  that would stampede the fleet the moment the scheduler returns. That is systemd's
  `Persistent=true` behaviour reproduced deliberately, which is why the scheduler's own
  timer sets `Persistent=false`.
- **The shard COUNT comes from run state, not from the override.** `Reconcile` creates one
  row per shard, so from then on the rows ARE the count, and a claim, a preview and the
  report read them. Reading `ingest_schedule.shards` instead is a second source for one
  fact, and an integration test caught them disagreeing (24 rows materialised, `Shards = 1`
  claimed) before the code ever ran. The reconcile is the one write that reads the
  override's count, and it reads INSIDE its own statements, never from the tick's settings:
  a tick holds the count it read when it started, and that can be older than the schedule. Passed
  in, a stale low count deletes the unclaimed rows an operator just seeded for a raise (the
  next tick recreates them due at once, so the stagger is gone), and a stale high one
  recreates rows an operator just dropped. One statement is one snapshot, so a count and
  its rows written in one transaction are seen whole or not at all, and a shard count may
  change while the scheduler runs. One race is left: a delete that is already waiting on
  idle rows an operator has just UPDATED re-checks those rows but not the count it read when
  it started, so after lowering a count let one tick pass before raising it again with new
  due times (inserting the rows afresh is not affected).
- **A run keeps the shard count it was CLAIMED with.** `ClaimDue*Runs` stamps it in
  `ingest_run_state.claimed_shards` and `RecordRunFinish` clears it. The count names the run:
  `--shard=i/n`, and the unit's `-<i>` suffix when n > 1 (`unitName`). The in-flight queries
  read the stamp back instead of recounting rows, because a recount after a count change
  names a unit that never existed; systemd answers "not found", `Finished` reads that as a
  clean end, and the claim is released while the crawl still runs, its finish lost and a
  second launch free to overlap it. Heavy or light pool membership of an in-flight run
  follows the stamp too, so a run stays in the pool whose budget it was claimed against.
  `ingest_schedule.heavy` is still read live. A claimed row with no stamp was claimed by a
  binary older than the column, or met by the migration on rows that are not the scheduled
  `1..ingest_schedule.shards` (a sweep or a resize left them, so they are not what the run
  was launched with and the migration stamps only the rows that are), and falls back to the
  row count. A stamp on an unclaimed row (the older binary never clears one) describes
  nothing and is ignored. Only the deploy of the column leaves such runs behind, with no
  stamp or with one left over from an earlier run, and a count changed, or a provider
  disabled or left without a live board (the sweep drops its idle rows), while one is in
  flight names the wrong unit again: change no count, disable no provider and retire no
  provider's last live board from the migration until `SELECT provider, shard FROM
  ingest_run_state WHERE claimed_at < '<when the deploy ended>'` returns nothing.
- **A provider whose shard LAYOUT is changing launches nothing.** The claim and the preview
  skip every row of a provider unless its rows are exactly `1..ingest_schedule.shards` and
  every run in flight was claimed under that count (one with no stamp matches). Lowering 3
  shards to 1 keeps the row of a claimed shard 3 until its run ends (a claimed row is never
  deleted), so shard 1 would count the rows and run as `--shard=1/2`, leaving the missing
  shard's companies uncrawled for a cadence, and the retired row, released and due, would
  start as `3/2`, which `cmd/ingest` rejects. Raising 1 shard to 3 with the whole-provider
  run in flight would start shards 2 and 3 over companies that run already holds, and a
  count changed again before the reconcile leaves rows that fit no count. The wait ends with
  the run: its claim is released and the next reconcile drops a surplus row or adds a
  missing one. That is the reaper's doing, within a tick of the unit ending, so it costs at
  most the run's timeout. A claim the reaper cannot read or record (systemd or the database
  failing) is not reclaimed on expiry while the layout is changing, as it is otherwise: it
  holds the provider until the reaper succeeds or an operator releases it, which is the
  safe side of a worker that may still be alive.
- **A disabled provider's run state is DELETED, not left idle.** Keeping the row would leave
  a months-old `next_due_at` that fires the instant it is re-enabled, and it would force an
  `enabled` predicate into the claim query that it does not otherwise need.
  The sweep takes the providers the tick read when it started, so a provider enabled again
  with its stagger seeded in the same transaction can have the new idle rows swept by a tick
  that began before the commit, and the next reconcile recreates them all due at once.
  Seeding a tick later does not help: the first tick after the enable creates the rows due
  at once too, and may start several shards together. Where the stagger matters (instahyre's
  search is throttled), stop the timer around the commit and let a tick in flight end: no
  tick can then sweep the rows, and the first one after the start finds them staggered.
- **A finished run tells nobody, so the scheduler must ASK.** `cmd/ingest` knows nothing
  about the scheduler, and a transient unit just ends. `Scheduler.reap` therefore queries
  the service manager about every claimed run before counting capacity. Without it,
  `claimed_at` would be set at claim and cleared by nothing: every successful run would
  occupy a slot forever and the fleet would saturate permanently after `Cap` launches — with
  every check green and exit code 0. That is why `Launch` does NOT pass `--collect`:
  systemd already collects a SUCCESSFUL transient unit, and that absence is how the reaper
  reads success, while a failed one lingers long enough for its exit code to be read. The
  absence is also why the unit it asks about must be exactly the one launched: see the
  claimed shard count above.
- **During cutover there are TWO concurrency ceilings and they cannot see each other.** The
  static units go through `ingest-slot.sh`'s 10 flock slots; the scheduler's transient units
  bypass it and obey `INGEST_SCHEDULER_CAP`. A half-cut-over fleet can run 20 crawls on a
  host calibrated for 10 — the I/O saturation that produced nginx 504s. The runbook steps
  the scheduler's cap up in proportion to the share of providers it owns.
- **`--no-block` is not a nicety, it is what makes the units transient.** `systemd-run`
  waits for the start JOB, and for `Type=oneshot` that job completes only when `ExecStart`
  has EXITED — so without the flag ONE launch blocks the tick for the whole crawl, up to
  4500s. The scheduler's own unit is `TimeoutStartSec=45`, so systemd killed every tick
  mid-launch: claims released, already-started runs orphaned, and the transient units went
  on crawling with nobody tracking them. It shipped without the flag and the fleet looked
  half-alive rather than dead, which is why it survived a shadow day. Measured on the host
  2026-09-21: 8s for `sleep 8` without it, 0s with it. `Launch` also `reset-failed`s the
  unit name first, best-effort — a failed transient unit holds its name, systemd refuses a
  second unit under a held name, and `Finished` only resets the runs the scheduler was
  still TRACKING, so a tick that died between launching and recording held that provider's
  name for ever.
- **The heavy reservation may not take the LAST slot.** `HeavyCap` is carved out of `Cap`
  to protect the light tail from a burst of long sharded crawls, so a reservation that
  leaves the tail zero slots has inverted its own purpose. Clamping it to `Cap` alone is
  what did exactly that on 2026-09-18: the host lowered `INGEST_SCHEDULER_CAP` to 4,
  nothing set `HeavyCap` (there was no environment variable for it at all), it resolved to
  `DefaultHeavyCap` 5, was clamped to 4, and the light pool was budgeted **zero slots**.
  The tick reported `saturated=false` — one empty pool is not fleet saturation — and
  `launched=0`, which is what a quiet fleet with nothing due also reports. 78 providers
  stopped crawling for three days behind a green unit. `INGEST_SCHEDULER_HEAVY_CAP` now
  exists so the two numbers are tuned together, the clamp stops one short of `Cap`, and
  `report` prints both caps and names a starved pool in words. `Cap` 1 is the one case with
  no answer: one slot cannot be split, and the heavy pool keeps it.
- **A saturated tick claims NOTHING and says so.** Not "claims and discards" — every due row
  stays claimable for the next tick, because advancing a due time under saturation would
  skip a cycle rather than defer it. `ingest-slot.sh` logged its skips for the same reason: a
  fleet that quietly stops crawling looks identical to a healthy one.
- **`managed` is ROLLOUT-ONLY.** While the static timers still run, only a managed provider
  is driven, so the two cannot both crawl one provider. This temporarily INVERTS the
  absence rule above, and task 8.5 of the change drops the column. A rollout default that
  outlives its rollout would restore the exact failure this package removes.

## How it works

`cmd/ingest-scheduler` runs once a minute (`Type=oneshot`, so it cannot stack on itself)
and calls `Scheduler.Tick`:

1. `Repo.Eligible` — the roster from `boards`, each provider resolved through `Effective`
   against its override or the defaults.
2. Partition: disabled (a decision), unmanaged (a rollout state — reported SEPARATELY,
   because during cutover it holds ~226 providers and would bury the two genuinely off),
   refused (a key the gate rejected), schedulable.
3. `Repo.Reconcile` — one run-state row per shard (the count read from `ingest_schedule` by
   the statement itself), surplus shards dropped, providers absent from the list forgotten.
   That last delete is the sweep `gen-ingest-timers.sh` promised in its header and never
   actually had.
4. `Repo.InFlight` and the cap decide the budget. `DefaultCap` is 10 — `ingest-slot.sh`'s
   calibrated value, carried over unchanged so this change is about the mechanism and does
   not re-tune throughput at the same time.
5. Shadow (default) → `Repo.PreviewDue` reports and mutates nothing.
   Apply → `Repo.Claim` under `FOR UPDATE ... SKIP LOCKED` (a provider whose shard layout
   is changing is skipped), then `Launcher.Launch` per run.
6. A failed launch is recorded with exit code 126 and its claim released at once, rather
   than idling that shard for the whole reclaim window over an error already known.

The launch passes the same timeout to the run as `INGEST_RUN_TIMEOUT_SECONDS` (`--setenv`), so
`cmd/ingest` can stop its crawl a reserve short of the kill and still sweep — a process cannot
read its own unit's `TimeoutStartSec`, and one value feeding both keeps the deadline it plans for
the one systemd enforces.

Every run reads the shared environment file and then, if it exists,
`ingest-env/<provider>.env` beside it (`EnvironmentFile=-…`, so a missing one is no error and
its values win). That is where a knob meant for ONE provider goes — `BODY_REFRESH_DAYS` is
the case: in the shared file it would re-read the bodies of the whole fleet.

A run becomes a TRANSIENT systemd unit (`systemd-run`), not an instance of a static
template, because the per-run timeout varies (3000s generally, 4500s for the
per-posting-detail providers) and a template carries one value. The launcher omits
`--collect` so failed units retain their exit status until the reaper reads it; successful
units are garbage-collected automatically.

## The measurements this inherits

These numbers came from `gen-ingest-timers.sh`'s comments and are the reason the overrides
are what they are. A number that outlives its measurement becomes folklore, so they live in
`ingest_schedule.notes` as well as here.

- **paylocity — 24 shards, 4500s.** ~9,477 boards. Measured ~10.42 s/board on the unsharded
  run (288 boards in 3000s). 395 boards per shard × 10.42 s ≈ 4,117 s, which is why the
  timeout is raised past the generic 3000s rather than the shard count cut to fit it. Before
  sharding, a run reached ~3% of the file and — crawl order being fixed with no resume
  cursor — hit the same leading slice every cycle while 74% of its live jobs sat unswept.
- **instahyre — 3 shards, 12h, 8400s.** One size bucket per shard (boards 1, 2, 3). The
  search is app-throttled (429 at ~23 requests a minute from the crawl host), so it is paced
  at one request every 20 s, and a full pass of ~719 pages cannot fit one run. The large
  bucket's 285 pages are ~95 min, then up to 600 page reads at 1 s are ~10 min: ~6,300 s of
  fetch. A 7200s timeout less the 10 min sweep and 5 min write reserves leaves exactly
  6,300 s, the worst case with zero slack; 8400s leaves ~20 min of margin. The three boards
  carry distinct labels ("Instahyre small companies", "... medium companies", "... large
  companies") because `Config.Shard` deals companies, not boards: one shared label would put
  every bucket on shard 1. Shard rows are created staggered 4 h apart in the same transaction
  as `shards=3` (a new shard is due at once). The stagger is set once and can collapse after a
  scheduler outage, and it never restores itself: shards then run together at up to 9
  requests a minute, and a 429 fails their walks, so those buckets go a cycle unread (see
  providers/instahyre.md). Each bucket refreshes every 12 h, inside the 48 h sweep.
- **workday — 6 shards.** ~6,165 boards, 429-throttled too hard to finish in one run.
- **oracle — 4 shards, 4500s.** 796 boards with a per-posting detail fan-out, ~6.82 s/board.
  Unsharded it reached ~35% before the timeout; 18% of its live jobs stayed unswept for days.
- **join — 5 shards.** Metered by REQUEST RATE, not concurrency. Raised from 4 to 5 alongside
  a pace drop to 1.5 req/s: refusals accelerated through a long run at 2 req/s, which reads
  as a cumulative budget on top of the per-second one. At 1.5 req/s a shard is ~35 min of
  requests, which only a 5-way split keeps under the timeout.
- **eightfold — 4 shards.** Egresses through the residential proxy (its edge IP-blocklists
  the prod address). A few boards are enormous (nvidia/hp/citi), so sharding isolates them
  and staggering keeps the shards off each other's single proxy IP.
- **dayforce — 4 shards, 4500s**; **workstream — 2 shards, 4500s** (paced to ~0.5 req/s by
  its origin; the FIRST crawl hydrates every posting, ~4,700 requests over two hours, and
  will hit the timeout a couple of times — expected and safe, since a timed-out run still
  persists what it hydrated).
- **The twelve 3h providers** (bamboohr, icims, paycom, gupy, mycareersfuture, ukg,
  careerplug, jibe, jazzhr, vagas, apple, taleo): measured 2026-07-31 to average ≥25 min per
  run and together 65% of all ingest busy-time. Crawled hourly they never finished a sweep.
- **reed — 6h.** A per-hour API request quota its full crawl blows past (403 "exceeded your
  per-hour request limit").
- **bayt, gulftalent — disabled.** Both egress via the Chrome-fingerprint client, which has
  no proxy support, and both hard-403 the prod datacenter IP. An hourly timer only churned
  403s and `board_health` noise. Re-enable once proxy support is wired for that client.
