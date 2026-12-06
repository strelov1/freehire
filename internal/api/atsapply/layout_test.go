package atsapply

import (
	"net/url"
	"testing"
)

// The two platforms this package can drive, and the values it drives them by.
//
// Every number and string here was read off a live posting, which is the point: a submit
// click cannot be withdrawn, so what triggers one is measured rather than inferred. See
// layout.go's own comment for the two occasions this package inferred instead.
func TestLayoutFor_KnowsTheTwoProvidersWithAFillPath(t *testing.T) {
	gh, ok := layoutFor("greenhouse")
	if !ok {
		t.Fatal("greenhouse has no layout")
	}
	want := formLayout{
		formSelector: "application-form", submitSelector: "#submit_app", addressBy: byID,
		host: "job-boards.greenhouse.io", euHost: "job-boards.eu.greenhouse.io", pagePath: "/embed/job_app?for=%s&token=%s",
		idsInQuery: true,
	}
	if gh != want {
		t.Errorf("greenhouse layout = %+v, want %+v", gh, want)
	}

	// Measured on jobs.lever.co/coderio/6ce0e52b-e7bc-462f-ac9e-1d31c8c0e037/apply,
	// 2026-09-09: the form carries the same id Greenhouse's does, the button a person
	// clicks is #btn-submit, and the inputs carry no id at all — only name.
	lv, ok := layoutFor("lever")
	if !ok {
		t.Fatal("lever has no layout")
	}
	wantLever := formLayout{
		formSelector: "application-form", submitSelector: "#btn-submit", addressBy: byName,
		host: "jobs.lever.co", euHost: "jobs.eu.lever.co", pagePath: "/%s/%s/apply",
	}
	if lv != wantLever {
		t.Errorf("lever layout = %+v, want %+v", lv, wantLever)
	}
}

// A platform nobody measured is never driven. Its attempts park for the reason that is true
// of them — no fill path exists — rather than reaching a browser on a page this package
// knows nothing about.
func TestLayoutFor_RefusesAProviderWithNoFillPath(t *testing.T) {
	for _, provider := range []string{"ashby", "workable", "recruitee", ""} {
		if _, ok := layoutFor(provider); ok {
			t.Errorf("layoutFor(%q) returned a layout; no fill path exists for it", provider)
		}
	}
}

// The registry and fillProviders answer one question in two files, and must not drift: a
// platform Submit will try to fill, with no layout to fill it by, would reach a submit
// click with selectors matching nothing.
//
// This passes trivially while Greenhouse is the only entry in fillProviders. It starts
// carrying weight when a platform is added THERE — adding one to layouts alone creates no
// risk, since the containment runs in one direction only.
func TestLayoutFor_CoversEveryFillProvider(t *testing.T) {
	for provider := range fillProviders {
		if _, ok := layoutFor(provider); !ok {
			t.Errorf("%q is in fillProviders but has no layout", provider)
		}
	}
}

// The selector must address a field the way its platform names it — and a name carrying
// brackets (Lever's `urls[LinkedIn]`, and every employer question as
// `cards[<uuid>][field0]`) must survive quoted intact, since brackets are selector syntax
// when unquoted.
func TestFieldSelector_AddressesAFieldTheWayItsPlatformNamesIt(t *testing.T) {
	if got := fieldSelector("first_name", byID); got != "#first_name" {
		t.Errorf("byID selector = %q, want #first_name", got)
	}
	if got := fieldSelector("name", byName); got != `[name="name"]` {
		t.Errorf("byName selector = %q, want [name=\"name\"]", got)
	}
	if got := fieldSelector("urls[LinkedIn]", byName); got != `[name="urls[LinkedIn]"]` {
		t.Errorf("byName selector for a bracketed name = %q, want it quoted intact", got)
	}
}

// Lever keeps its layout without being a fill provider, and that is not an oversight. The
// layout's form page is what tells ANY executor which page the form is on, and the cloud
// agent that now submits Lever reads it through agentTargetURL. The submit selector and
// addressing beside it are dormant rather than dead — they are what a Lever fill path would
// need again if the captcha ever stopped deciding these attempts.
func TestLeverKeepsItsLayoutAfterMovingToTheCloudAgent(t *testing.T) {
	layout, ok := layoutFor("lever")
	if !ok {
		t.Fatal("lever lost its layout, so nothing knows its form is at /apply")
	}
	if layout.pagePath != "/%s/%s/apply" {
		t.Errorf("lever pagePath = %q, want the posting plus /apply", layout.pagePath)
	}
}

// Lever renders the posting and the application form on two different pages, so its form is
// the posting plus /apply: a live attempt on queue entry 6 parked as unrecognized_form_layout
// when the worker opened the posting page, which loaded fine and had no form on it
// (freehire, 2026-09-10). Greenhouse is sent to its embed page, which serves the same form as
// the hosted posting page without that page's redirect to an employer's own careers site.
func TestFormURL_SendsEachPlatformToThePageItsFormIsOn(t *testing.T) {
	cases := []struct {
		provider, externalID, posting, want string
	}{
		{"greenhouse", "garnerhealth:6181651004", "https://job-boards.greenhouse.io/garnerhealth/jobs/6181651004",
			"https://job-boards.greenhouse.io/embed/job_app?for=garnerhealth&token=6181651004"},
		{"greenhouse", "acme:42", "https://job-boards.eu.greenhouse.io/acme/jobs/42",
			"https://job-boards.eu.greenhouse.io/embed/job_app?for=acme&token=42"},
		{"lever", "jobgether:08a82436-bd70-48bc-8304-1355c12a74ae", "https://jobs.lever.co/jobgether/08a82436-bd70-48bc-8304-1355c12a74ae",
			"https://jobs.lever.co/jobgether/08a82436-bd70-48bc-8304-1355c12a74ae/apply"},
		{"lever", "acme:abc-123", "https://jobs.eu.lever.co/acme/abc-123/apply",
			"https://jobs.eu.lever.co/acme/abc-123/apply"},
	}
	for _, c := range cases {
		layout, _ := layoutFor(c.provider)
		got, err := layout.formURL(c.externalID, c.posting)
		if err != nil {
			t.Errorf("%s formURL(%q): %v", c.provider, c.externalID, err)
			continue
		}
		if got != c.want {
			t.Errorf("%s formURL(%q) = %q, want %q", c.provider, c.externalID, got, c.want)
		}
	}
}

// A Greenhouse posting's stored URL is the board API's absolute_url, which an employer can set
// to any site of their own. That site, or a redirect from it, must never be what the worker's
// browser opens: it would reach the worker host's loopback and private network (SSRF).
func TestFormURL_IgnoresWherePostingURLPoints(t *testing.T) {
	for _, posting := range []string{
		"http://attacker-site:8080/careers?gh_jid=1",
		"http://169.254.169.254/latest/meta-data/",
		"http://127.0.0.1:8080/",
		"https://job-boards.eu.greenhouse.io.attacker.example/acme/jobs/1",
		"",
	} {
		for _, provider := range []string{"greenhouse", "lever"} {
			layout, _ := layoutFor(provider)
			got, err := layout.formURL("acme:1", posting)
			if err != nil {
				t.Fatalf("%s formURL(posting %q): %v", provider, posting, err)
			}
			u, err := url.Parse(got)
			if err != nil {
				t.Fatalf("%s formURL(posting %q) = %q, unparsable: %v", provider, posting, got, err)
			}
			if u.Scheme != "https" || u.Host != layout.host {
				t.Errorf("%s formURL(posting %q) = %q, want https on %s", provider, posting, got, layout.host)
			}
		}
	}
}

// The board and posting id are spliced into the platform's page, so each is escaped for
// where it lands: a name carrying URL syntax stays one path segment or one query value and
// cannot steer the browser elsewhere on (or, with '@' or a backslash, off) that host. A name
// stored percent-encoded is not encoded twice, and one decoded from a job link (Lever's
// "1840&Company") still reaches its form.
func TestFormURL_KeepsEachIDInItsSegment(t *testing.T) {
	cases := []struct {
		provider, externalID, want string
	}{
		{"lever", "1840&Company:abc-123", "https://jobs.lever.co/1840&Company/abc-123/apply"},
		{"lever", "stony%20creek:abc-123", "https://jobs.lever.co/stony%20creek/abc-123/apply"},
		{"lever", "acme:42/../../x", "https://jobs.lever.co/acme/42%2F..%2F..%2Fx/apply"},
		{"lever", "evil.example/x:42", "https://jobs.lever.co/evil.example%2Fx/42/apply"},
		{"lever", "acme:42?x=1#y", "https://jobs.lever.co/acme/42%3Fx=1%23y/apply"},
		{"lever", `acme\evil:42`, "https://jobs.lever.co/acme%5Cevil/42/apply"},
		{"greenhouse", "1840&Company:42", "https://job-boards.greenhouse.io/embed/job_app?for=1840%26Company&token=42"},
		{"greenhouse", "stony%20creek:42", "https://job-boards.greenhouse.io/embed/job_app?for=stony+creek&token=42"},
		{"greenhouse", "acme&token=1:42", "https://job-boards.greenhouse.io/embed/job_app?for=acme%26token%3D1&token=42"},
	}
	for _, c := range cases {
		layout, _ := layoutFor(c.provider)
		got, err := layout.formURL(c.externalID, "")
		if err != nil {
			t.Errorf("%s formURL(%q): %v", c.provider, c.externalID, err)
			continue
		}
		if got != c.want {
			t.Errorf("%s formURL(%q) = %q, want %q", c.provider, c.externalID, got, c.want)
		}
		if u, err := url.Parse(got); err != nil || u.Host != layout.host {
			t.Errorf("%s formURL(%q) = %q, left %s", c.provider, c.externalID, got, layout.host)
		}
	}
}

// An id with no board, no posting, or a dot segment for either names no page; the attempt
// fails rather than opening a guessed one.
func TestFormURL_RefusesAnIDThatIsNotABoardAndAPosting(t *testing.T) {
	layout, _ := layoutFor("lever")
	for _, externalID := range []string{"", "acme", "acme:", ":42", "..:42", "acme:..", "acme:.", "%2E%2E:42"} {
		if got, err := layout.formURL(externalID, "https://jobs.lever.co/acme/42"); err == nil {
			t.Errorf("formURL(%q) = %q, want it refused", externalID, got)
		}
	}
}
