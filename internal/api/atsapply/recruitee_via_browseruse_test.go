package atsapply

import "testing"

// Recruitee reached a fully-resolved Plan since its stored-form fallback landed but was in
// neither fillProviders nor browserUseProviders, so every attempt parked with
// reasonSubmissionNotImplemented. Its form is on the posting page, which is the page the
// cloud agent is handed (see TestCloudAgentTargetIsThePostingURLForRecruitee).
func TestRecruiteeGoesThroughTheCloudAgent(t *testing.T) {
	if fillProviders["recruitee"] {
		t.Error("recruitee is a fill provider; no chromedp DOM-fill path was built for it")
	}
	if !browserUseProviders["recruitee"] {
		t.Error("recruitee is not routed to the cloud agent, so it would park instead of being submitted")
	}
	if !browserUseEligible("recruitee", Plan{}) {
		t.Error("browserUseEligible(recruitee) = false, want true")
	}
}
