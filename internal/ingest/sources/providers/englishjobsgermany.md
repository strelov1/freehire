# English Jobs in Germany (`englishjobsgermany`)

- On 2026-12-08, the public sitemap at `https://englishjobsgermany.com/sitemap.xml`
  listed 6,898 posting URLs at `/jobs/<24 lowercase hexadecimal characters>`. It
  also lists landing pages. Count the URLs as listed postings, which can include
  old open applications and non-tech roles. Leave tech selection to ingest.
- The public detail page serves `JobPosting` JSON-LD with title, employer,
  description, location, employment type and posting date. Keep the posting URL
  as the destination. The site's apply button requires a free account. Do not use
  the application URL embedded in page state. The crawler uses only the public
  sitemap and public posting pages, with one request per second and a budget of
  120 new pages per run.
