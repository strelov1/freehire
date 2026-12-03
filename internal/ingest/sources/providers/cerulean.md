# Cerulean

Cerulean is a job board for luxury professionals. The adapter reads the public [Search API](https://ceruleanjobs.com/about/developers/#the-search-api). The board is a keyword such as `software engineer`. The optional region is an API location such as `United States`. Results identify the hiring house and carry a plain-text excerpt, an optional posting date and the original Cerulean listing URL. The same listing has one global slug across searches.

A board reads up to five pages of 48 results per crawl. The normal FreeHire HTTP client sends the project User-Agent. The [reuse terms](https://ceruleanjobs.com/about/developers/#terms-and-attribution) require a visible Cerulean credit and a link to each original posting. The source credit uses the canonical listing URL. FreeHire’s apply redirect uses the verified employer destination when available.

The liveness worker reads `GET /api/jobs/{slug}` for the stored posting. A matching listing with explicit `status: closed` and `canApply: false` counts toward FreeHire's usual two confirmations. An open job can temporarily lack an apply link. Missing search results, a 404, an unexpected slug, a redirect or a malformed response provide no evidence of closure.
