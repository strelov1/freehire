package main

import "context"

// crawlPatterns are the Common Crawl CDX patterns for providers whose prober has no discover of
// its own. Each matched URL is turned into a board id by atsboard's recogniser, so a hit names a
// board the same way the catalogue does. See commonCrawlCandidates for the pattern shapes.
var crawlPatterns = map[string][]string{
	// Default region only: an EU board (jobs.eu.lever.co) comes from a seed, probed with -region eu.
	"lever":           {"jobs.lever.co/*"},
	"smartrecruiters": {"jobs.smartrecruiters.com/*", "careers.smartrecruiters.com/*"},
	"workable":        {"apply.workable.com/*"},
	"recruitee":       {"*.recruitee.com"},
	"teamtailor":      {"*.teamtailor.com"},
	"bamboohr":        {"*.bamboohr.com"},
	"breezy":          {"*.breezy.hr"},
	"pinpoint":        {"*.pinpointhq.com"},
	"personio":        {"*.jobs.personio.de", "*.jobs.personio.com"},
	"jazzhr":          {"*.applytojob.com"},
	"jobvite":         {"jobs.jobvite.com/*"},
	"icims":           {"*.icims.com"},
	"freshteam":       {"*.freshteam.com"},
	"keka":            {"*.keka.com"},
	"zohorecruit":     {"*.zohorecruit.com"},
	"darwinbox":       {"*.darwinbox.in"},
	"gem":             {"jobs.gem.com/*"},
	"bizneo":          {"*.bizneo.cloud"},
	"concludis":       {"*.concludis.de"},
	// Common Crawl sees few coveto tenants: a label is the customer number and coveto's DNS has
	// no wildcard, so a sweep of the number range resolving k<n>.coveto.de is the fuller seed,
	// passed as a file.
	"coveto":    {"*.coveto.de"},
	"dvinci":    {"*.dvinci-hr.com", "*.dvinci-easy.com", "*.dvinci.de"},
	"easycruit": {"*.easycruit.com"},
	"hirehive":  {"*.hirehive.com"},
	// Homerun's DNS answers every label, so a sweep proves nothing; the crawl's tenant hosts are
	// the seed.
	"homerun":        {"*.homerun.co"},
	"hroffice":       {"*.inhroffice.com"},
	"inploi":         {"www.inploi.com/company/*"},
	"kenjo":          {"*.kenjo.io"},
	"meincheckin":    {"*.mein-check-in.de"},
	"onlyfy":         {"*.onlyfy.jobs", "*.jobbase.io"},
	"polymer":        {"jobs.polymer.co/*"},
	"recruitify":     {"*.recruitify.ai"},
	"rexx":           {"*.rexx-systems.com", "*.rexx-recruitment.com"},
	"seamlesshiring": {"*.seamlesshiring.com"},
	"talentstorm":    {"*.talentstorm.de"},
}

// crawlDiscovery adds the crawlPatterns sweep to a prober that cannot discover by itself. Only
// for a seedless run: the wrapper hides the prober's optional seed-mapping halves.
func crawlDiscovery(provider string, p prober) prober {
	if _, ok := p.(discoverer); ok {
		return p
	}
	if _, ok := crawlPatterns[provider]; !ok {
		return p
	}
	return crawlDiscoverer{prober: p, provider: provider}
}

type crawlDiscoverer struct {
	prober
	provider string
}

func (d crawlDiscoverer) discover(ctx context.Context, c httpClient) ([]string, error) {
	var out []string
	for _, pattern := range crawlPatterns[d.provider] {
		boards, err := commonCrawlCandidates(ctx, c, pattern, recognizedBoard(d.provider))
		if err != nil {
			return nil, err
		}
		out = append(out, boards...)
	}
	return out, nil
}
