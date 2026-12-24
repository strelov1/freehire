package sources

import "net/http"

// boardlessJobBoardSources lists public national and specialist job boards with no tenant key.
func boardlessJobBoardSources(c HTTPClient) []Source {
	helloworkHTTP := c
	if direct, ok := c.(*Client); ok && direct != nil {
		// The adapter paces its own retries. Keep every new wire attempt above that limiter.
		singleAttempt := *direct
		singleAttempt.maxRetries = 0
		singleAttempt.refusalClient = nil
		if direct.httpClient != nil {
			transport := *direct.httpClient
			transport.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
			singleAttempt.httpClient = &transport
		}
		helloworkHTTP = &singleAttempt
	}
	return []Source{
		// Unstop: Indian student and early-career platform, jobs and internships. The open
		// catalogue is one keyless public search feed per kind with bodies inline, paced to its
		// robots.txt Crawl-delay (pacedUnstopGetter). A page is several megabytes and can outlast the
		// shared client's timeout. The crawl host is refused, so it egresses through the proxy
		// (proxy.go). See unstop.go.
		NewUnstop(pacedUnstopGetter(withLongTimeout(c))),
		// ICTJobs: Switzerland's IT-only job board. post-sitemap.xml names the whole catalogue;
		// posting pages carry a schema.org JobPosting. Paced, see ictjobs.go.
		NewICTJobs(c),
		// Saramin: South Korea's largest general job board, every trade. The site's own category
		// listing names the whole catalogue; each new posting's body is read from the iframe its page
		// embeds. Paced, and the edge wants the browser-compatible User-Agent. See saramin.go.
		compatibleUASource(c, NewSaramin),
		// VietnamWorks: Vietnam's largest job board, listed from the search API its own frontend
		// calls and hydrating each new posting's body from the flight stream its page inlines.
		// Served over plain HTTP. See vietnamworks.go.
		NewVietnamworks(c),
		// eFinancialCareers: the global finance and fintech job board, read from the JSON search
		// API behind its own frontend (rows carry the whole body), the whole catalogue every run,
		// cut by country and sector under the search's 10,000-result cap. Plain HTTP from the
		// crawl host. See efinancialcareers.go.
		NewEFinancialCareers(c),
		// Authentic Jobs: a design and developer job board, boardless, read whole from
		// /job-sitemap.xml with each posting page's schema.org JobPosting (the site left WordPress
		// in 2026-12). Paced, see authenticjobs.go.
		NewAuthenticJobs(c),
		// JobKorea (jobkorea.co.kr): South Korea's general job board, read whole from the sitemaps
		// robots.txt names, each new posting's page and body frame read by a plain client. The site
		// drops the crawl host's IP, so it egresses through the proxy (proxy.go). See jobkorea.go.
		NewJobKorea(c),
		// HelloWork (France): a window of the catalogue read from the site's clean-URL landing pages,
		// because robots.txt disallows every query string and the sitemap host answers 403; each new
		// posting's body is read from its page, paced to one request a second. Cloudflare challenges
		// every plain client, so on the crawl host it is rebuilt over the Scrapling tier
		// (scraplingtier.go). See hellowork.go.
		NewHelloWork(helloworkHTTP),
		// karriere.at: Austria's largest general job board, enumerated from its jobs sitemap, each new
		// posting read from its page's schema.org JobPosting over a plain client. See karriereat.go.
		NewKarriereAt(c, c),
		// DOU (jobs.dou.ua): Ukraine's IT job board behind a Cloudflare challenge, so on the crawl host
		// it is rebuilt over the Scrapling tier (scraplingtier.go). One RSS feed per category names
		// the postings; each new posting's page states the employer and the body. See dou.go.
		NewDOU(c),
	}
}
