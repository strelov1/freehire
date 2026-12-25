**WorkLLama note** (`workllama`): the anonymous jobs service answers on EVERY tenant host and
on the shared `hiring.workllama.com` alike — the shared host is pinned so one board address has
one request target. The SPA's own request body carries `geoLocation` with lat/long and a
`radius`; sending zeros ANSWERS "no jobs" (errorCode 1111) for the same tenant the minimal body
lists (measured 2026-12-07 on MATRIXCARE), so the adapter sends the minimal body — no geo, no
radius (radius optional: omitted, 0 and 25 answer identically), empty `keywords` required (a
non-empty one filters by title). The listing rows carry the FULL `jobPostingDescription`,
byte-identical to the detail call's, so there is no hydration pass. A posting's canonical SPA
address is `/atsuser/jobdetails/<id>` — the trailing slug is decoration (a wrong one answers
200 too). An unknown companyCode answers 200 with `errorCode` absent and `publishedJobs: []`,
the same shape a quiet tenant gives. The `errorCode` "1111" reading conflates "exists, no
postings" with "no such tenant"; the catalogue is the authority on what exists. Board id is the
company code the SPA derives from its own subdomain (`matrixcare`), kept lower-case; the API
answers upper and lower case alike, the adapter sends it upper-cased. MatrixCare's public site
is a vanity candidate-connection storefront (`matrixcarejobs.agscandidateconnection.com`,
ApostropheCMS behind an AR/Prisma WAAS that refuses plain clients on the `/job/` paths with
curl's default UA) replicating the same postings; the recognizer maps its posting paths to the
tenant board. The domain fronts other Unicru tenant portals (bmo, amazon, gsk via
crt.sh) — none verified, all declined.

**A subdomain that is not the company code.** `agileonepharma.workllama.com` serves company code
`MERCK` (the portal page states `companyCode: 'MERCK'`), `merck.workllama.com` does not resolve, and
asking the API for `AGILEONEPHARMA` or `PHARMATEMPJOBS` answers an empty list. Such a board is
`<subdomain>/<company code>`: `agileonepharma/merck`. To add a tenant, open its portal, read
`companyCode` in the page source and check that the listing is not empty. The public storefront
`pharmatempjobs.workllama.com` shows the same ids; the recognizer maps its posting links to this
board. Verified 2026-12-23 (5 postings). Its rows carry two traps: temporary assignments have
employment code `01` (Full Time), so the placement text wins, and two of five US rows are priced in
`COP`, so peso pay outside Colombia is dropped.

**User-Agent.** The platform's WAAS firewall answers 403 ("Request violates WAAS Firewall rule") to
a User-Agent holding `http://`-style links or `bot`, so the shared client's string cannot read any
board. The adapter sends `freehire/0.1 (freehire.me)`, which still names the project. The jobs API
host has no `robots.txt` and the portal's allows everything (checked 2026-12-23).
