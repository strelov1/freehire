package sources

// apacCISSources are national job boards of Asia-Pacific and the CIS (see All).
func apacCISSources(c HTTPClient) []Source {
	return []Source{
		// Workforce Australia: the Australian government's job board. Boardless; the search's
		// excludeExternal filter keeps the ~8k postings employers placed there (the other ~172k rows
		// of its 181k are syndicated Adzuna copies with no employer). One walk of ~82 pages, rows
		// carry the whole body so there is no detail request. See workforceaustralia.go.
		NewWorkforceAustralia(c),
		// Jobs.ge: Georgia's main job board, boardless. The listing pages are the live set (the
		// sitemap also names expired ads); each new ad's body is read from its English page, or
		// the Georgian one when that is the template. Paced, see jobsge.go.
		NewJobsGe(c),
	}
}
