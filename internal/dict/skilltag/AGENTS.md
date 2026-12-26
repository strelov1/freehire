# internal/dict/skilltag — Skill Tagging Dictionary

Deterministic skill tagging feeds a Meilisearch facet (`jobs.skills` text[], not enrichment JSONB).

## Design

- **Curated alias→canonical dictionary**, not NLP. Resolves known aliases, emits nothing for unknowns (**never guesses**). Same design as `internal/dict/location`.
- Parses job description at ingest, persists to `jobs.skills` (text array of canonical skill names). Stored beside, not inside, the `enrichment` JSONB blob — `cmd/enrich` never clobbers it.
- `jobview.FromRow` serves `jobs.skills` directly as the top-level `skills` field (**dict-only** — enrichment.skills excluded from served facet, kept raw in JSONB).
- Indexed as a Meilisearch facet; dictionary change needs `cmd/backfill-derive` + `cmd/reindex` to reach existing jobs.
- **Ambiguous words need corroboration; proper-noun ones also need a capital.** A word in `ambiguousWords` (react, networking, sap) tags only beside a strong match. The `properNounWords` subset (react, swift, rust, spring, express) must also appear capitalized somewhere in the text (`React`, `REACT`): a support posting naming Zendesk still writes "react quickly" in lowercase, and corroboration alone kept that tag. A caller parsing a skill LIST rather than prose (a CV's Skills section, an aggregator's structured tags) passes `WithSkillList()`, which drops the capital rule and keeps corroboration. `Canonicalize` applies neither rule.
- **A currency code beside an amount is money, not a skill.** `PHP` is also the Philippine peso and `CAD` the Canadian dollar, so `stripMarkup` blanks a colliding code written next to a price ("PHP 42,600-54,200/month", "5.50-7.00 CAD per hour") before any pass runs (freehire#4980). A bare version stays the language ("PHP 8", "Laravel 10 PHP 8.2", "PHP 7.4-8.3"), as does a year ("SolidWorks 2024 CAD"): an amount counts as money only with a pay period, a currency sign, a `k` suffix, a thousands group or 4+ digits, two decimals, or a range reaching two digits. `currencyCodes` lists only the codes an alias spells, and a test fails when a new alias collides with an ISO 4217 code missing from it — each collision is a decision: list the code, or exempt it in the test with the reason (`cve`: "CVE 2024-12345" would read as a price).
- **A phrase that spells a skill without asking for it is blanked** (`notASkillRE`, in `stripMarkup`). AI-training gigs write "help teach AI systems", "shape how AI learns" and "grant Accessibility permissions" (a macOS toggle for the screen recorder) on every posting, which tagged `ai` and `accessibility` whatever the craft. Only those exact phrasings go; "accessibility standards", "AI tools" and "train AI models" (an ML engineer's duty) still tag.

## Procurement vocabulary

`procurement.go` holds the buyer's craft (strategic sourcing, purchase orders, inventory and
supply-chain management, category management, spend analysis, `rfx`, `mrp`, `excel`), mined from
live Purchasing/Procurement Specialist postings. Its canonicals are derived into
`nonCorroboratingPhrases`: a duty names the posting's trade, not a technology, so none may lift the
gate off `ai` or `crm`. Rules that are easy to undo by accident:

- **No bare `sourcing`, `procurement`, `supply chain` or `excel`**: talent sourcing is a recruiter's
  skill (`talent-sourcing`), the others are boilerplate or an English verb. Excel resolves only through
  qualified phrases ("Microsoft Excel", "advanced Excel", "proficient in Excel").
- **`supplier management` and `supplier relationship management` are aliases of `vendor-management`**,
  not a second canonical.
- **`RFI` is not an acronym alias** (radio-frequency interference); `RFQ`/`RFP` are, uppercase only.
  `MRP` resolves as an acronym only inside an operations-like category (`procurementCategories`).
- CIPS is a credential, so it lives in `internal/dict/certification` and only affects CVs.

## Finance vocabulary

`finance.go` holds the craft of banks, payment companies, investors and insurers, and the finance words
of an executive's CV (`p-and-l-management`, `mergers-and-acquisitions`, `fp-and-a`), counted on live
postings. Its canonicals are derived into `nonCorroboratingPhrases`. Rules that are easy to undo by accident:

- **Kinds of one thing share a canonical**: market and operational risk are `risk-management`, chargebacks
  and card issuing `card-payments`, transaction monitoring `aml`. A canonical takes a vector position for
  good (`internal/dict/skillvec`), so a product or standard seen in a handful of postings has none.
- **No bare `payments`, `payment processing`, `treasury`, `asset management`, `private equity` or
  `relationship management`**: each means something else, or names the employer, as often as the craft.
- **Fixed company sentences are masked before the phrase pass** (`companyLines` in `finance.go`): a bank
  that lists its own business lines, a duty of all its staff, a notice about fake recruiters. Without the
  mask each of them puts a finance skill on every posting of that employer.
- **`digital transformation` counts bare on a CV only** (`resumeAcronyms`). In a posting it is as often the
  employer's pitch, so there it needs "strategy", "roadmap", "programme" or "project" after it.
- **SWIFT in capitals beside payments words is the interbank network** (`casedContextPhrases`), which tags
  `payment-systems` and hides the word from the language's alias. A text that names iOS, Xcode, Kotlin or
  "Swift programming" always means the language.

## People-development vocabulary

`people_development.go` holds the craft of changing how an organisation works, in English,
Danish, German, Dutch, French, Spanish, Portuguese and Polish: change management (`forandringsledelse`), Prosci/ADKAR, facilitation (`facilitering`,
`proceskonsulent`), learning and instructional design (`ADDIE`), leadership development
(`lederudvikling`), organisational development (`organisationsudvikling`, `OD-konsulent`), OKRs,
service design, applied improv. Like procurement, its canonicals are derived into
`nonCorroboratingPhrases`. Rules that are easy to undo by accident:

- **Homonyms are masked per canonical** (`phraseGates` in `skilltag.go`), not dropped: the ITIL
  change desk ("incident, problem and change management", "IT change management"), API and
  microservice "service design", "machine learning design", the payment facilitator and the
  "leadership development opportunities" perk are blanked only while their own canonical is read.
- **No bare `facilitation`, `facilitate` or `change manager`**: "facilitation payments" is
  anti-bribery boilerplate, the verb is everywhere, the change manager is also ITIL's.
- **Only the singular, organisational change is an alias in other languages**: the plural
  change desks ("gestion des changements", "gestión de cambios", "gestão de mudanças",
  "zarządzanie zmianami") are ITIL's, German "Änderungsmanagement" is engineering change, and
  Polish "rozwój organizacji" is "help the company grow" boilerplate.
- **`OKR` and `ADDIE` are uppercase acronyms only**: "okr." is a Czech district, Addie a name.
- **"Stakeholder engagement" is an alias of `stakeholder-management`**, and "AI change
  management" of `ai-enablement`, not new canonicals. `stakeholder-management` is
  non-corroborating too: every coordinating role names it.

## The three sides of a canonical

A canonical slug carries three things, all owned here because the canonical set is owned
here, and none derivable from the others:

| Side | Where | What it answers |
|---|---|---|
| the slug | `dictionaries*.go` (`dictionaries.go` assembles the tables; the entries live in `dictionaries_words*.go`, `dictionaries_phrases_*.go`, `dictionaries_ambiguity.go`, `dictionaries_acronyms.go`) | what text resolves to it (`k8s` → `kubernetes`) |
| the label | `labels.go` | how it is written for a reader (`ci-cd` → `CI/CD`) |
| the description | `descriptions.tsv` | what the thing *is* (`dbt` → a SQL transformation tool) |

`Aliases(canonical)` (`aliases.go`) inverts every alias tier at once — the glossary's
"also written as". It deliberately flattens tiers that do NOT resolve under the same
conditions (a résumé acronym is not accepted on job text): it answers "what else is this
called?", not "may I resolve this here?". Anything asking the second question goes
through `Parse`.

### The description dictionary

- A TSV, not a Go map: one row per canonical (923 after the 2026-09 occupational-safety
  batch), each value a sentence — one
  unquoted line per skill is what a reviewer can actually read a wave of.
  `internal/dict/location` ships `cities1000.tsv` the same way.
- **The loader is strict** where location's is tolerant — a malformed row fails the
  build rather than being skipped. That file is GeoNames' output; this one is ours, so a
  bad row is a mistake in this repository.
- `cmd/gen-skill-descriptions` drafts a wave with an LLM and **prints** it. A human edits
  and commits. Nothing is generated at request time, and no serving path imports an LLM
  client.
- **Coverage is total, and a test says so**: a canonical with no description fails the
  build, the same absolute rule the labels carry. It got there behind a ratchet — a
  `describedFloor` that only ever rose — because 863 reviewed sentences in one pull
  request is a review nobody performs. The ratchet is gone; adding a skill now means
  adding its description in the same commit.
- `Description` still answers `""` for a slug that is not a canonical — the surfaces
  that render it must not print a placeholder — but no canonical reaches that path any
  more, which is why the chip's reveal is unconditional.

### Not a personal competency

`competency.go` (`notACompetency`, read through `NotACompetency`) lists the canonicals that name
something a **job** is or uses rather than something a person knows: a delivery or business model
(`saas`, `iaas`) and a vendor (`openai`, `anthropic`, `mistral` — the companies; their products
`claude` and `chatgpt` are not in the set). One flat `skills` list serves two meanings: as a
search facet `/jobs?skills=saas` is a useful filter, as a candidate skill gap "Missing: SaaS" is
meaningless (freehire#4605).

- **Read by the match panel only** (`internal/candidate/jobmatch`): the facet, `jobs.skills`, the
  Meilisearch index and the glossary keep these tags, so a change to the set needs no
  `cmd/backfill-derive` and no `cmd/reindex`.
- **Standards, regulations and tools are deliberately not in it** (`gdpr`, `iso-27001`, `soc-2`,
  `datadog`, `newrelic`): a role is really about them and people put them on a CV. Add a slug only
  when nobody would ever write it on a CV as a skill they hold.

## What a word boundary is, and why it is not ASCII

Every alias here is ASCII, which is exactly what made it tempting to test a boundary
by looking at ASCII bytes — and that is a statement about the TERM, not about its
NEIGHBOURS. Both places a boundary is decided read Unicode:
`wordmatch.TechTermBoundary` (the phrase pass) and `wordTokenRE` (the word pass).

A byte-level test reads any letter outside ASCII as a separator, so a curated alias
becomes a whole word inside every accented or non-Latin one. Measured over 4,800 live
prod descriptions from eight sources (2026-09-03), fixing it removed **89 tags across
74 postings (1.5%) and added none** — widening the class can only ever lengthen a
token, so it removes fragment matches and can never lose a term the text states:

| False tag | Came from |
|---|---|
| `typescript` ×51 | the `ts` alias inside Swedish `möts` |
| `elk` | Hungarian `elkészítése` — 18 of 110 postings on a live Hungarian IT crawl |
| `express` / `nim` / `vue` | Portuguese `expressão`, Catalan `mínim`, French `prévue` |

Some of the removals are second-order and correct: an ambiguous single word (`ai`,
`erp`, `networking`) tags only when a strong match corroborates it, so a posting whose
only strong match was the false `typescript` loses both.

The one thing it gives up: an English tech word inflected with a foreign suffix —
Russian `devopsа` — used to match by the same accident that caused the false
positives. That was 1 posting in 4,800, and the Russian sources lost essentially
nothing, because Russian postings write the term with a space or a hyphen.

## Convention

- `internal/dict/skilltag/` owns the dictionary parser and canonical vocabulary.
- Adding a skill: add an alias→canonical mapping in the dictionary source. The canonical set is owned by `internal/dict/skilltag` alone — skills are a free source fact with no controlled `enrich` vocabulary (unlike regions/seniority/category, there is no `enrich.*Values` for skills).
- **A phrase that is only a skill in some contexts is gated in the dictionary, never in `Parse`.** Add an entry to `phraseGates` (`industrial_maintenance.go`) keyed by the canonical: `requiresContext` (a regexp the text must also match), `allowedCategories` (a `WithAcronymCategory` that satisfies the gate instead), `excludes` (a longer phrase to erase first, because it names a different skill). `incident-response` needs a security context; `reliability-engineering` is the plant discipline, so SRE wording is erased and the rest needs an industrial category or the equipment phrase. `Parse` evaluates the one table and knows no canonical by name — a new `if m.canonical == …` in it is the thing this replaces. A surface that resolves only by its CAPITAL and only beside a context ("Cursor" beside another AI coding tool) goes in `casedContextPhrases` (`dictionaries_acronyms.go`) instead; when the same letters are another skill's word ("SWIFT" the network, Swift the language), its `excludesContext` and `hides` say so there. That tier is deliberately kept out of `aliasIndex`/`Aliases()`: as a bare spelling it is the ordinary word, and the glossary must not say "cursor" names the editor. Whether a phrase counts is a dictionary fact; the only home for it is one of these tables.
- No LLM dependency — instant, deterministic.
