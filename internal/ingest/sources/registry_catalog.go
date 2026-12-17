package sources

// catalogBoardSources are small boards each read through its own public listing: a sitemap of
// posting pages carrying a schema.org JobPosting. All are boardless (see All).
func catalogBoardSources(c HTTPClient) []Source {
	return []Source{
		// freelancermap: DACH/UK/EU freelance IT projects posted by agencies and companies; one
		// sitemap names the live projects, each page carries a JobPosting. See freelancermap.go.
		NewFreelancermap(c),
		// Undutchables: a Dutch recruitment agency; one vacancy sitemap, each page a JobPosting
		// under the agency's name. See undutchables.go.
		NewUndutchables(c),
	}
}
