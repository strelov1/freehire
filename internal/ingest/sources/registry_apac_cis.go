package sources

// apacCISSources are national job boards of Asia-Pacific and the CIS (see All).
func apacCISSources(c HTTPClient) []Source {
	jobsgeHTTP := c
	if direct, ok := c.(*Client); ok && direct != nil {
		// The adapter paces every request itself (3 s apart); the client's own retries would
		// bypass that limiter and are what CloudFront counts. One wire attempt per paced call.
		single := *direct
		single.maxRetries = 0
		jobsgeHTTP = &single
	}
	// Workforce Australia rides the long-timeout transport; see registerLongTimeoutTransports.
	return []Source{
		// Jobs.ge: Georgia's main job board, boardless. The listing pages are the live set (the
		// sitemap also names expired ads); each new ad's body is read from its English page, or
		// the Georgian one when that is the template. Paced, see jobsge.go.
		NewJobsGe(jobsgeHTTP),
	}
}
