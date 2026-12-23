package sources

// recruitmentAgencySources are the recruitment agencies' own job searches: one agency, one
// company name, a board per country site (see All).
func recruitmentAgencySources(c HTTPClient) []Source {
	return []Source{
		// Michael Page: board = a country site's host; listing walked to its end, posting pages
		// read for new postings only. See michaelpage.go.
		NewMichaelPage(c),
	}
}
