package atsapply

import (
	"fmt"
	"strings"

	"github.com/strelov1/freehire/internal/application/autoapply"
	"github.com/strelov1/freehire/internal/ingest/applyform"
)

// agentTargetURL is the page the cloud agent is told to open for a posting: the same form
// page the local browser opens (formURL) for a platform with a layout. A platform without one
// gets its posting URL, as before; the agent runs in browser-use's network, not ours.
//
// Teamtailor and Manatal are the exceptions among the layout-less providers: each form is a
// separate page, derived by applyform from the posting's own URL (the same address its schema
// was fetched from, so the agent is never sent to a page that was resolved from another).
// Ashby is the third: see ashbyPostingPage.
func agentTargetURL(claimed autoapply.Claimed) (string, error) {
	_, postingID, _ := strings.Cut(claimed.ExternalID, ":")
	switch claimed.Provider {
	case "ashby":
		return ashbyPostingPage.formURL(claimed.ExternalID, "")
	case "teamtailor":
		target, ok := applyform.TeamtailorFormURL(claimed.JobURL, postingID)
		if !ok {
			return "", fmt.Errorf("atsapply: teamtailor posting %s: its URL is not a /jobs/%s posting, so there is no form page to open", claimed.ExternalID, postingID)
		}
		return target, nil
	case "manatal":
		target, ok := applyform.ManatalFormURL(claimed.JobURL, postingID)
		if !ok {
			return "", fmt.Errorf("atsapply: manatal posting %s: its URL is not a careers-page.com /job/%s posting, so there is no apply page to open", claimed.ExternalID, postingID)
		}
		return target, nil
	}
	layout, ok := layoutFor(claimed.Provider)
	if !ok {
		return claimed.JobURL, nil
	}
	return layout.formURL(claimed.ExternalID, claimed.JobURL)
}

// ashbyPostingPage is where the agent opens an Ashby posting, whose form is on the posting
// page: that page on Ashby's own board, built from the board-namespaced id as a layout builds
// its form page. It is not a layout (Ashby has no chromedp path); it only borrows formURL.
// Never the stored posting URL: ingest moves that to the employer's own careers page when the
// board's Ashby-hosted site is off (internal/ingest/sources/providers/ashby.md), and the agent
// would carry the applicant's answers and résumé there. On such a board this page answers 404
// and the attempt fails, as it did before the link moved.
var ashbyPostingPage = formLayout{host: "jobs.ashbyhq.com", pagePath: "/%s/%s"}
