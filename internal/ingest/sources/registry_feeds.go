package sources

// feedBoardSources are small boards read through a public search index or a feed of the newest
// postings, boardless with the employer read per posting (see All).
func feedBoardSources(c HTTPClient) []Source {
	return []Source{
		// 80,000 Hours Job Board: curated impact-organisation roles read from the board's public
		// Algolia index. See eightythousandhours.go.
		NewEightyThousandHours(c),
		// Secret Tel Aviv Jobs: Israeli tech employers; the RSS feed of the 50 newest active
		// postings, each new one read from its page's JobPosting. See secrettelaviv.go.
		NewSecretTelAviv(c),
	}
}
