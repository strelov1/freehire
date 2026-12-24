# PageUp

The board is the tenant's numeric institution id on `careers.pageuppeople.com`. Facts below were
measured on the 212 catalogue boards on 2026-12-24.

- **The RSS feed is the listing.** `/{id}/{portal}/{locale}/rss` is one unpaginated document with
  every open posting and its full body (`job:description`, namespace `http://pageuppeople.com/`; the
  plain `description` is a teaser). It is served keylessly without a WAF, including for tenants whose
  career site has moved behind one. On all 146 boards that state a count the feed held at least that
  many, never fewer, and none of the 20,428 items lacked an id or a title or repeated an id. So the
  adapter fails a feed that is shorter than the count or has an unreadable item, and closes nothing.
- **The search page says where the tenant is.** `GET /{id}/cw/en/search/` with
  `X-Requested-With: XMLHttpRequest` answers in one of four ways:
  - JSON with `count` (72 boards): the default portal, `cw/en`.
  - A redirect on the same host to the tenant's portal (75 boards), such as `/873/cw/en-us/search` or
    `/438/caw/en/search`. Take the portal from it: on tenants outside `cw`, `/cw/en/rss` is empty or a
    static feed years old.
  - A redirect to the employer's own domain (57 boards), often after the portal one. The feed is under
    the last portal the chain named; North Memorial's is named only by the domain itself
    (`jobs.northmemorial.com/nmh/en-us`). Read that way, the feed held every posting of the domain's
    sitemap on 55 of the 56 tenants with openings; AHPRA's sitemap lists another employer's. The domain
    sits behind an AWS WAF challenge, but `https://{domain}/cw/en/job/{id}` still leads to the posting on
    every one of them. The canonical job link does not; it lands on the domain's home page.
  - 404 (8 boards, mostly NSW agencies that publish on the state's own board). The posting page is a 404
    too, so the posting links to `job:applyLink`, which opens the application form. Only here does a
    feed that is a 404 as well mean the tenant is gone.
- **Redirects must not be followed**, or the client ends on the WAF page. The registry hands the adapter
  a client that refuses them, and `StatusError.Location` carries the target.
- **The largest feed (873, 40 MB) took 15.5 s** from the crawl host, so the client has the long timeout.
- **`job:location`** separates places with a comma and no space, and writes a nested place as
  `VIC|Northern Suburbs`. **`job:workType`** is each tenant's own wording (757 labels), not an enum.
- **The feed has no employer name**, only an empty channel title. The application form's page title has
  it ("Begin application - University of Canberra"), which is how to name a board stored under its number.
- **Some ids are PageUp's own demo tenants**: 101 and 218 ("Aqua", the same 255 test postings), 600
  ("AquaCorp") and 1030 ("Recruitment Marketing Reserve"). Do not add them.
- **A moved tenant often has a `clinch` board too**, for the same career site read from its sitemap. Both
  list the same postings, but PageUp's feed also carries every body, date and closing date.

Earlier attempts that parsed the listing's HTML are in the
[completion evidence](../../../../docs/investigations/2026-11-15-ingest-completion.md) and the
[migration ledger](../../../../docs/investigations/2026-11-15-ingest-pageup.md).
