# Aggregators and mirrors of postings crawled at the source

This project does not crawl aggregators whose postings it already reads from the employer's ATS
board or from the national board they copy. It samples the aggregator once, adds any employer
board the sample shows missing, and leaves the aggregator out.

## Why this is out of scope

Checked live on 2026-12-17. "Open in the catalogue" means an open posting from the same company
(`company_slug`) with the same title (`lower(title)`), or an active board for the ATS board an apply
link points to.

Aggregators of ATS postings, measured:

- **RemoteLeaf**: 25 ATS boards recognised in sampled apply links, 24 already active; the missing
  one (`workable/winred-1`) was added.
- **Relocate.me**: 16 boards recognised, 15 active; `dover/edgescaleai` was added.
- **JobHunter.my**, **Real Work From Anywhere**: every recognised board already active.
- **ClimateTechList**: 17 boards recognised, all active; the employers it links outside an ATS
  (Vestas, Lucid Motors, Voi) are crawled too.
- **Remote First Jobs**: of 200 sampled postings, 186 from a company in the catalogue and 162 open
  with the same title.
- **Hitmarker**: 191 and 145 of 200; the top employers are NVIDIA, AMD and Dell (Workday).
- **Flexa**: 180 and 129 of 200; most of the remaining titles differ only in wording.
- **LaraJobs**: 106 and 64 of 151 (74 with a near title); the newest postings are copied from
  Indeed, LinkedIn and ATS boards and are mostly unrelated to Laravel.
- **Web3 Career**: of its 64 newest postings, 61 from a company in the catalogue and 41 open with
  the same title. Its sitemaps also keep postings from 2024 whose `validThrough` passed long ago,
  so a generic sitemap board would keep re-reading expired pages.
- **WeAreDevelopers**: 193,244 "jobs found", but 23 of the first 25 are `/jobs/ext/` reposts with
  17 of 24 apply links on careerbuilder.com; its own partner board is about 50 postings.
- **Empllo** (now Remotely, tryremotely.com): 387 and 262 of 400 postings sampled from its public
  API (the newest 200 and 200 from 5,000 back). 188 of the 400 are on-site roles (Domino's alone
  55), 63 are Jobgether reposts, and its apply link is its own page, not the employer's.
- **EU Remote Jobs** (2026-12-16): about 96% of fresh postings were duplicates and the deep pages
  held no live posting missing from the catalogue; one missing board was added.
- **EuroTechJobs**: of 45 sampled postings, 56% open in the catalogue (Arm, Aptiv, Tesla, Nvidia,
  Ciklum, Endava). The rest, about 130 postings, are server-rendered pages with no JSON-LD and no
  posting date, and applying goes through a login on the site, not to the employer.
- **IamExpat Jobs** (Netherlands): 203 postings, about 10 new a day, almost all from recruitment
  agencies (Undutchables, Abroad Experience, Adams, Projob) with generic or agency apply links, at
  2.4 MB a page. Undutchables is read from its own site.

Aggregators of ATS postings that hide the apply link or wall it off, so the only thing to take
from them would be company names: **TrueUp** and **Lenny's Jobs** (one data set; the apply link
needs an account), **Simplify** (apply goes through a `/jobs/click` redirect that `robots.txt`
disallows), **Levels.fyi Jobs** (AWS WAF captcha; the sitemaps list companies, not postings),
**Hiring Cafe** and **Remote Rocketship** (a Cloudflare challenge on every page; Remote Rocketship's
API is paid), **Golang Cafe** (a Vercel checkpoint), and **Glassdoor** (a bot wall over Indeed and
ATS reposts; its terms forbid scraping). Each says it reads employers' career pages, which is what
the ATS adapters and the company sweep do here.

Mirrors of national boards crawled here:

- **HireSeeker**: an hh.ru mirror. Its posting JSON-LD carries `identifier: {name: "hh", value:
  <hh id>}` and an "Открыть на hh.ru" link, and the descriptions are rewrites of hh's text. `hh` is
  crawled.
- **Pers.Market**: 21,575 postings in its sitemap, mostly copies of Работа России; a sampled ad was
  found as is in the trudvsem API. `trudvsem` is crawled.
- **Facancy**: of 80 newest apply links, 44 go to hh.ru, 10 are an email and 4 a Telegram link; the
  employer sites among the rest (MTS, Wildberries, MegaFon) are crawled.
- **HelloWorld.rs**: the same posting ids and URL scheme as Infostud (`/posao/<slug>/<company>/<id>`;
  767891 and 771641 are on both). `infostud` is crawled.

Revisit if a sample of an aggregator shows a material share of postings from companies that are
not in the catalogue, or if its apply links stop resolving to boards that are.

## Prior requests

- 2026-12-16: a request to add EU Remote Jobs (euremotejobs.com).
- 2026-12-17: a 175-source job-search catalogue, checked source by source.
