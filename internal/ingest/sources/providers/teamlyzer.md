# Teamlyzer (`teamlyzer`)

**Teamlyzer traps** (`teamlyzer`; live-verified 2026-12-20 from a residential IP, plain
project User-Agent):

- The catalogue is `https://pt.teamlyzer.com/companies/jobs` (about 1,250 IT postings on
  2026-12-20), paged by `?page=N`, 43 cards per page: 40 regular postings plus 3 promoted cards
  repeated at the top of every page. The adapter deduplicates by the numeric id at the end of
  `/companies/<company>/job/<slug>-<id>` and ends the walk on the first page that adds no id.
  Page 33 carries only the repeated promoted cards; page 34 answers an empty page but a later
  page can serve promoted cards again, so "no new id" — not an empty card list — is the end.
- Do not list from `companies/jobs-sitemap.xml`: it capped at 1,200 job URLs on 2026-12-20 and
  missed current postings (including recent Company pages). It also carries 503 filtered listing
  URLs; robots.txt only blocks `/api/v1/`, `/companies/industries/*` and comments, but the
  paginated listing is the complete route.
- Each job page carries a schema.org `JobPosting` `ld+json` block with the full description,
  employer name, dates, employment type, skills, optional EUR salary and structured location.
  The description is plain prose (not HTML); it is still passed through html unescape +
  sanitizer like the other JSON-LD detail boards.
- The external id is the numeric suffix of the job URL (not `identifier.value`): the listing
  pages expose only the URL, and `identifier.value` is a UUID used by Teamlyzer's external
  `/companies/get-job/<uuid>` redirect links (a native posting's UUID redirects to the employer's
  own ATS page). The numeric suffix stays stable when the slug is retitled; the URL's slug
  changes without changing the id.
- `jobLocation` often states only `addressCountry: "PT"`; remote postings set `jobLocationType:
  TELECOMMUTE` and `applicantLocationRequirements` names the accepted country. Location falls
  back to applicant countries when no locality/region exists. For a remote posting with
  applicant countries, those countries are used alone — the office address country is not
  combined with them; nonremote postings use their address country. Countries are normalized
  through `NormalizeCountry`.
- There is no robots.txt Crawl-delay for the listing or posting pages, but an unpaced walk of
  the 33 listing pages (twice) plus a couple of detail fetches drew a connection refusal from
  the site on 2026-12-20. The adapter paces every listing and detail request at one a second
  across the run (a shared limiter, burst 1); hydration is bounded at 400 unseen postings per
  run with 4 workers and a 5-minute deadline margin. Seen postings are re-listed by identity.
- **`fullCatalog`.** Every run walks the listing to its end or fails (page error, empty first
  page, or page cap reached); a listed posting left for the budget, deadline, or a failed detail
  is yielded as a `DeferredDetail` identity, so the source-scoped sweep closes a posting whose
  employer has left the catalogue without closing posts the run merely deferred.
