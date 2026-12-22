package atsapply

import (
	"testing"

	"github.com/strelov1/freehire/internal/application/autoapply"
)

// Lever's forms carry an invisible hCaptcha — measured 2026-09-10 on 10 of 12 live
// postings — and this package's own headless Chrome passes it about one attempt in eight,
// with nothing about the browser moving the odds. The cloud agent runs a hardened browser
// behind residential proxies and solves supported captchas itself, so Lever goes there
// instead of down a fill path that mostly cannot finish.
func TestLeverGoesThroughTheCloudAgent(t *testing.T) {
	if fillProviders["lever"] {
		t.Error("lever is still a fill provider; its own Chrome loses the captcha coin toss seven times in eight")
	}
	if !browserUseProviders["lever"] {
		t.Error("lever is not routed to the cloud agent, so it would park instead of being submitted")
	}
}

// The agent is told which page to open, and for Lever that is not the posting URL: the
// posting carries the description and no form at all. A live attempt already parked as
// unrecognized_form_layout for exactly that reason on the Chrome path — handing the same
// wrong URL to the agent would repeat it, only slower and for money.
func TestCloudAgentIsSentTheFormsOwnPage(t *testing.T) {
	posting := "https://jobs.lever.co/acme/abc-123"

	got, err := agentTargetURL(autoapply.Claimed{Provider: "lever", ExternalID: "acme:abc-123", JobURL: posting})
	if err != nil {
		t.Fatal(err)
	}
	if want := posting + "/apply"; got != want {
		t.Errorf("agentTargetURL = %q, want %q", got, want)
	}
}

// A provider whose posting URL IS the form page is handed it unchanged.
func TestCloudAgentTargetIsUnchangedWhereTheFormLivesOnThePosting(t *testing.T) {
	posting := "https://acme.recruitee.com/o/backend-engineer"

	got, err := agentTargetURL(autoapply.Claimed{Provider: "recruitee", ExternalID: "acme:12345", JobURL: posting})
	if err != nil {
		t.Fatal(err)
	}
	if got != posting {
		t.Errorf("agentTargetURL = %q, want it unchanged", got)
	}
}

// Greenhouse is sent by the cloud agent too: this host's own Chrome submitted every
// candidate's application from the host's address, and lost the invisible reCAPTCHA as
// often as it passed it.
func TestGreenhouseGoesThroughTheCloudAgent(t *testing.T) {
	if fillProviders["greenhouse"] {
		t.Error("greenhouse is still a fill provider, submitting from this host's own address")
	}
	if !browserUseProviders["greenhouse"] {
		t.Error("greenhouse is not routed to the cloud agent, so it would park instead of being submitted")
	}
}

// What an external agent is told can be completed without a person covers both paths.
// It read fillProviders alone, so Lever stopped being advertised the day it moved to the
// cloud agent — and Greenhouse would have followed.
func TestSubmittableProvidersCoversTheCloudAgent(t *testing.T) {
	t.Setenv("AUTO_APPLY_BROWSERUSE_ENFORCE", "1")
	got := SubmittableProviders()
	for _, p := range []string{"greenhouse", "lever", "ashby", "workable"} {
		if !got[p] {
			t.Errorf("SubmittableProviders() lacks %q", p)
		}
	}
}

// In shadow mode the cloud agent sends nothing, so nothing it would send is advertised.
func TestSubmittableProvidersOmitsTheCloudAgentInShadowMode(t *testing.T) {
	t.Setenv("AUTO_APPLY_BROWSERUSE_ENFORCE", "")
	if got := SubmittableProviders(); got["greenhouse"] || got["workable"] {
		t.Errorf("SubmittableProviders() = %v in shadow mode", got)
	}
}

// Recruitee's form is on the posting page itself: measured 2026-11-27 on three open live
// postings (a *.recruitee.com board and a custom careers domain), each answering 200 with
// <form id="offer-application-form"> and no redirect. So, like Ashby, it needs no URL
// derivation — the posting URL is the form page.
func TestCloudAgentTargetIsThePostingURLForRecruitee(t *testing.T) {
	posting := "https://careers.acme.com/o/staff-backend-engineer"

	got, err := agentTargetURL(autoapply.Claimed{Provider: "recruitee", ExternalID: "acme:2709227", JobURL: posting})
	if err != nil {
		t.Fatal(err)
	}
	if got != posting {
		t.Errorf("agentTargetURL = %q, want the posting URL unchanged", got)
	}
}
