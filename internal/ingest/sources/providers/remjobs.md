# RemJobs (`remjobs`)

The live domain is `www.remjobs.works`. Public remote hubs expose their latest
cards as server-rendered HTML. Crawl the broad remote listings and selected
worldwide technology hubs, deduplicating by the ID at the end of the job link.
The full description and employer apply URL require a subscription. The
adapter publishes a preview of the public card fields and links to the listing. The
public hub pages are a bounded sample, so absence is weak evidence.

A card names its place in the `title` of the element before its date. The cards changed on
2026-12-17, and until 2026-12-25 every new posting was stored without a place. A card without
one is now reported unreadable: its stored row stays open, and a hub of nothing else fails the
crawl, so the next change shows. The company's industry can follow its name in the same line
("Acme · HR/Recruiting tech"). The same page lists 40 older postings as plain links without a
salary or a category; they are not read.
