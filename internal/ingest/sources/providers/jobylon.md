# Jobylon (`jobylon`)

One sitemap (`emp.jobylon.com/sitemap-jobs.xml`, 5,266 postings on 2026-12-25) names every public
posting; the facts come from the posting page's JobPosting. `robots.txt` allows a general crawler
everything but `/jobs/*/preview/`.

**A posting outside the sitemap is no longer public**, so the source closes by source
(`fullCatalog`). On 2026-12-16 Jobylon dropped 629 employers from the sitemap, and 4,607 of their
postings stayed open here because the company-scoped close never meets an employer that lists
nothing. Of 72 such postings sampled on 2026-12-25, 45 were closed (404, or a page without a
JobPosting), 19 were live pages marked `noindex, nofollow`, and 8 redirected to the employer's own
careers site (HEMA, WE Fashion, Dirk, Philadelphia). All ten sampled postings of the sitemap were
live and carried no such mark.

**A closed posting answers 200** with `noindex, nofollow` and no JobPosting, so a listed page with
that mark is dropped like a 404. A routine crawl reads only the pages of new postings, so a stored
one stays open until the sitemap drops it, or until a run that reads its page again (a refetch, or a
row without a description) finds the mark. Any other page that could not be read leaves the posting's
identity in the crawl: closing by source must not take a posting the sitemap still names. For the
same reason every jobs sitemap of the index is read, and one that fails or is empty fails the run.
