package sources

import "time"

func publicJobBoards(c HTTPClient) []Source {
	return []Source{
		NewEnglishJobsGermany(c),
		newJobMesh(c),
		newAarivi(c),
		newTechReferrals(c),
		remJobs{http: pacedHTMLGetter(c, time.Second, 1)},
	}
}
