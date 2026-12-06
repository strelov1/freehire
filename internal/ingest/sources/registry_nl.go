package sources

import "github.com/strelov1/freehire/internal/ingest/sources/aggregators"

// dutchSources are the Dutch boards and intermediaries (see All).
func dutchSources(c HTTPClient) []Source {
	return []Source{
		// Dutch public boards: the central government (werkenvoornederland), the municipalities
		// (gemeentebanen) and the universities and research institutes (academictransfer). Each
		// is one posting sitemap; every new posting is hydrated from its page's ld+json.
		NewWerkenVoorNederland(c),
		NewGemeentebanen(c),
		NewAcademicTransfer(c),
		// WorkNew: a Dutch intermediary placing contractors with public bodies and companies. The
		// sitemap names the open postings; each new one is read from the job-details JSON its
		// Softr page loads. See aggregators/worknew.go.
		aggregators.NewWorkNew(c),
	}
}
