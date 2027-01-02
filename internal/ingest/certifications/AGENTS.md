# internal/ingest/certifications

Professional certifications in the `certifications` table (migration 0362), filled by
`cmd/ingest-certifications`, served by `/api/v1/certifications`
(`typespec/certifications.tsp`, `internal/api/handler/certifications.go`) and the
`/certifications` pages.

## Always true

- **Not a job source.** Nothing here writes `jobs`, `boards` or the search index. The run only
  reads the index, to count.
- **Slug = the dictionary's canonical** (`internal/dict/certification`) where it knows the
  programme, so a certification a CV claims and its page are one key. A new curated entry needs
  its name in `catalogue.go` there; a test holds the two together. Those names resolve through
  `CanonicalizeListed`, not `Canonicalize`: the talent network labels its cards by hand, so a
  catalogue-only certification on a CV does not reach a card yet. The
  slug is set once.
- **One row per slug.** When a source renames an id, or a programme moves between sources, the
  row follows its slug (`AdoptCertification`); a second entry under a slug is dropped.
- **Closing** is only by disappearance from its source, after three days. A fetch that fails,
  reads only part of its source (`ErrPartial`: one unreadable Microsoft page is enough),
  returns nothing, or returns under half of the open rows of that source closes nothing and
  fails the run. Removing more than half of the curated list in one change trips the same
  guard: close those rows by hand.
- **`job_count` is what `/jobs?q="<search_phrase>"` opens**, counted by the same search
  (`counter.go`). It is stored once a day, so the live page drifts from it; the page says when
  it was counted. A failed count keeps the previous one.
- **Microsoft's catalog lists retired programmes.** Only a programme's own page says so, which
  is why `mslearn.go` reads each one; a page answering 404 is not listed. Betas, the
  MCSA/MCSD/MCSE/MTA families and entries the catalog keeps beside their replacement are
  skipped. The summary is the subtitle's opening paragraphs, without its boxes and lists.
- **No partner links**: `url` is the issuer's own page, with no query.

## Search phrases (`phrases.go`)

The job search does **not** match a quoted phrase as a phrase. It requires each word somewhere
in the posting, in any order (Meilisearch `proximityPrecision: byAttribute`; SearchDB does the
same). So `"Professional Cloud Architect"` matches thousands of postings that never name it.

A phrase is listed only after a measurement on the live site: at least 12 full descriptions
sampled across the whole result set, at least 90% of them naming that certification. Below
that, or with fewer than 12 results, the certification has no phrase, so no count and no link.

- Measure before adding or changing a phrase. Read the postings, not only the substring: an
  acronym often means something else (`CSM` is also Customer Success Manager). `CSM`, `CSP`,
  `CMA` and `FRM` failed on meaning with and without a second word.
- Diacritics are folded: the Slovak `technik/čka` matches `CKA`. A second, ordinary word
  (`CKA Kubernetes`) removes such hits, and the same 90% rule applies to the pair.
- If the index ever moves to `byWord`, a two-word phrase of this kind starts requiring the
  words to be adjacent and finds nearly nothing: re-measure every phrase then.

## Sources

| Provider | Source | Notes |
|---|---|---|
| `curated` | `curated.go` and one `curated_*.go` per area | Programmes with no machine-readable catalog. Only ones that can still be earned; each URL checked by request when added. PMI and BGC answer 403 to every robot, so their URLs were confirmed through a search index |
| `microsoft-learn` | `learn.microsoft.com/api/catalog/?type=certifications` | About 150 page reads a run; Microsoft is not repeated in `curated` |
