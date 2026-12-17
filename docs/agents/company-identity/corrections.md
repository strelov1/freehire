# Company identity: corrections people propose (freehire#3895)

Part of the [company identity conventions](../company-identity.md): how a moderator decides a visitor's `same` or
`subsidiary` proposal, the website signal, and how namesakes enter through the board catalog.

The fold and the curated list cannot reach every duplicate, and nothing in them knows that two
DIFFERENT employers belong together. A signed-in visitor can propose either from a company page
(`POST /companies/:slug/relations`), and a moderator decides it in `/moderation?tab=companies`.
`internal/job/companyrelation` holds the rules.

- **`same`: one employer under two slugs.** Approval writes the alias with reason `moderator`
  (migration 0230, its own class so it can be reversed alone) and its folded key from the
  retiring company's NAME, then moves the jobs and reconciles the companies rows. Both writers
  go through `internal/job/companymerge` (record and repoint, re-key, reconcile), so a merge
  wave and a moderator's approval share the procedure, except that the approval's re-key also
  renames the moved jobs to the canon's name (when that name derives back to the canon's slug)
  and queues them for search, and that it runs
  inside the request. Moved rows keep the canon's name and slug if the alias is later dropped:
  re-deriving does not move closed or unchanged open rows back. It refuses
  what would break the registry silently: a retiring slug that is already someone's canon, a
  canon that is itself retired or whose own spelling already resolves to another company, a
  slug already merged elsewhere, and a folded key that already has a different canon.
  Approvals take an advisory lock (`fhcr`), so two checked against the same registry cannot
  together make a chain. The registry row commits before the move; a move
  that fails part-way leaves the proposal in the queue as approved, and approving it again
  resumes it while its alias stands; once the alias is dropped, the resume is refused. The
  folded key comes from the retiring slug's newest POSTING's spelling, as the merge worker
  reads it, not from `companies.name`, which can be a curated display name.
- **`subsidiary`: two employers, one owned by the other.** Novartis Slovenija is not Novartis,
  and merging the two would show one company's jobs under another's name. So nothing moves.
  `company_parents` links them, and each company page names the other (`parent`,
  `subsidiaries` on `GET /companies/:slug`). It is one level deep: a parent never has a parent,
  so no page walks a chain. A merge carries the retiring slug's subsidiaries to the canon, or to
  the canon's own parent when it has one.
- Neither table has a foreign key to `companies`, for the reason `company_slug_aliases` has none:
  a decision has to outlive the company row it was made about.

**The website is the merge signal sources can give us.** `sources.Job.CompanyWebsite` carries
an employer's own site where a source states it in a structured field. EURES does for about a
third of named employers in AT/BE/DE; its `legalID` was empty in every posting sampled. The
pipeline writes it to `company_info.feed_website`, never to `website`: the curated fillers
(Wikipedia, YC, an employer's claim) only fill a blank `website`, so a feed value there would
block them forever, and the logo map and the company header trust `website` as curated.
`cmd/report-company-website-twins` reads either key through `logodomain.Domain` (the logo map's
own reader) and lists the companies that share a website host while their
names fold apart: Forum Jobs' branches (all `forumjobs.be`), or a posting whose employer name
is really a job title. It is a report and never a merge, because a job board's or a group's
host can stand behind several employers. A person reads it and proposes the merges.

**Namesakes enter through the board catalog's name.** Most ATS adapters post under
`boards.company`, not a name from the payload, so two employers whose rows carry one name share a
slug (inhire/exa and recruitee/exa on `exa`), and a row with a wrong name puts an employer on
someone else's (greenhouse/xebialatam, named "LATAM Airlines"). The fold cannot see either case.
Neither can a rule at ingest: 16,344 slugs take postings from two or more first-party boards
(2026-11-24), and nearly all of them are one employer, chains and franchises above all.
`cmd/report-suspicious-boards` is the read-only CSV of candidates. It scans every open job, so
point it at the replica. A person repairs a row with `cmd/add-board --rename` (moves the board's
postings off the slug), or proposes a `same` merge when the row is one employer under two slugs.
