package sources

// remoteBoardSources are the remote-work boards and marketplaces: boardless, one global feed,
// company per posting (see All).
func remoteBoardSources(c HTTPClient) []Source {
	return []Source{
		NewRemoteOK(c),
		NewJobicy(c),
		NewWeWorkRemotely(c),
		NewNoDesk(c),
		NewJobspresso(c),
		NewJustRemote(c),
		// Jobgether: remote board re-listing employers' own ATS postings; sitemap + posting-page
		// JobPosting, paced and bounded per run. See jobgether.go.
		NewJobgether(c),
		// SkipTheDrive: WordPress remote board; listing = category pages, hydrating (body, location
		// and the employer's apply link are on the posting page). See skipthedrive.go.
		NewSkipTheDrive(pacedSkipTheDrive(c)),
		NewHubstaffTalent(c),
		// Braintrust: talent marketplace; the public list names each open posting's client (the
		// undisclosed ones are left out) and each new posting's page carries the body. Paced, see
		// braintrust.go.
		NewBraintrust(c),
		NewFlexProfessionals(c),
		NewCrossover(c),
		NewWorkingNomads(c),
		NewHimalayas(c),
		NewRemotive(c),
		NewRemotedotcom(c),
		NewRemotli(c),
		// RemoteJobsFinder: US remote/hybrid board; flat sitemap + posting-page JobPosting. See remotejobsfinder.go.
		NewRemoteJobsFinder(c),
		// Remote100k: remote $100k+ board; sitemap + posting-page JobPosting, paced and bounded per run.
		// See remote100k.go.
		NewRemote100k(c),
	}
}
