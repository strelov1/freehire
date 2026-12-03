# Cerulean

Cerulean is a job board for luxury professionals. The adapter reads the public [Search API](https://ceruleanjobs.com/about/developers/#the-search-api). The board is a keyword such as `software engineer`. The optional region is an API location such as `United States`. Results identify the hiring house and carry a plain-text excerpt, an optional posting date and the original Cerulean listing URL. The same listing has one global slug across searches.

A board reads up to five pages of 48 results per crawl. The normal FreeHire HTTP client sends the project User-Agent. The [reuse terms](https://ceruleanjobs.com/about/developers/#terms-and-attribution) require a visible Cerulean credit and a link to each original posting. Candidate links carry `utm_source=freehire.me`, `utm_medium=feed` and `utm_campaign=jobs-feed`. The stored URL stays canonical for duplicate detection and liveness.

A missing result from a keyword board is inconclusive. A closed job's page can still return HTTP 200. The liveness worker checks the entire open index by exact slug and uses the usual two confirmations before soft-closing a listing. On 2 December 2026, an exact search returned NetJets' software engineer opening in Columbus. The index returned zero results for Puig's closed Global Head of Media Data listing while its original page still returned HTTP 200.
