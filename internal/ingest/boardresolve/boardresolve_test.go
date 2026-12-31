package boardresolve

import (
	"context"
	"errors"
	"os"
	"testing"
)

type fakeFetcher struct {
	html string
	err  error
}

func (f fakeFetcher) GetText(_ context.Context, _ string) (string, error) {
	return f.html, f.err
}

func resolver(html string, err error) *Resolver {
	return &Resolver{http: fakeFetcher{html: html, err: err}}
}

func TestResolveDetectsGreenhouseEmbed(t *testing.T) {
	// A vanity careers page embedding Greenhouse — the board is in the embed script's for=.
	html := `<html><body>
	  <script src="https://boards.greenhouse.io/embed/job_board/js?for=talkspace"></script>
	</body></html>`
	src, board, canon, ok := resolver(html, nil).Resolve(context.Background(),
		"https://www.talkspace.com/careers/job?gh_jid=6118228004")
	if !ok {
		t.Fatal("ok=false, want the embedded greenhouse board detected")
	}
	if src != "greenhouse" || board != "talkspace" {
		t.Errorf("(source, board) = (%q, %q), want (greenhouse, talkspace)", src, board)
	}
	if canon != "https://www.talkspace.com/careers/job" {
		t.Errorf("canonical = %q, want the URL without query/fragment", canon)
	}
}

func TestResolveDetectsPeopleForceApplyUrl(t *testing.T) {
	// A company careers page on its own domain that links to its PeopleForce board — caught by
	// scanning the page's URLs through the full recognizer (atsdetect doesn't know peopleforce).
	html := `{"applyUrl":"https://akvelon.peopleforce.io/careers/v/215183-senior-dev/a/new"}`
	src, board, _, ok := resolver(html, nil).Resolve(context.Background(), "https://akvelon.dev/jobs/215183")
	if !ok || src != "peopleforce" || board != "akvelon" {
		t.Errorf("(%q,%q,%v), want (peopleforce, akvelon, true)", src, board, ok)
	}
}

// A regional board's region is read back from the stored URL, and the careers page's own address
// does not say it: the board's URL is the canonical one then.
func TestResolveKeepsTheRegionOfAnEmbeddedBoard(t *testing.T) {
	const page = "https://acme.com/careers?utm=x"
	for _, tc := range []struct{ name, html, canonical string }{
		{"lever EU", `<a href="https://jobs.eu.lever.co/Acme">Jobs</a>`, "https://jobs.eu.lever.co/Acme"},
		{"mokahr r1", `<a href="https://hire-r1.mokahr.com/social-recruitment/acme/100">Jobs</a>`, "https://hire-r1.mokahr.com/social-recruitment/acme/100"},
		{"lever US keeps the page", `<a href="https://jobs.lever.co/acme">Jobs</a>`, "https://acme.com/careers"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, _, canonical, ok := resolver(tc.html, nil).Resolve(context.Background(), page)
			if !ok || canonical != tc.canonical {
				t.Errorf("(canonical, ok) = (%q, %v), want (%q, true)", canonical, ok, tc.canonical)
			}
		})
	}
}

// An IdealTraits posting link names the employer's slug but not the business id its board is,
// so the link alone is unrecognised; the posting page links the employer's career site, which
// carries the id. The page is a real one, recorded for the sources adapter's tests.
func TestResolveIdealTraitsPostingThroughItsCareerSiteLink(t *testing.T) {
	page, err := os.ReadFile("../sources/testdata/idealtraits/job_367535.html")
	if err != nil {
		t.Fatal(err)
	}
	src, board, canon, ok := resolver(string(page), nil).Resolve(context.Background(),
		"https://app.idealtraits.com/career/Comma-Insurance/367535CPG")
	if !ok || src != "idealtraits" || board != "1162292" {
		t.Errorf("(%q,%q,%v), want (idealtraits, 1162292, true)", src, board, ok)
	}
	if canon != "https://app.idealtraits.com/career/Comma-Insurance/367535CPG" {
		t.Errorf("canonical = %q, want the pasted link", canon)
	}
}

func TestResolveDetectsDirectAshbyLinkOnPage(t *testing.T) {
	html := `<a href="https://jobs.ashbyhq.com/acme/uuid">Apply</a>`
	src, board, _, ok := resolver(html, nil).Resolve(context.Background(), "https://acme.io/careers")
	if !ok || src != "ashby" || board != "acme" {
		t.Errorf("(%q,%q,%v), want (ashby, acme, true)", src, board, ok)
	}
}

func TestResolveDetectsWorkdayLinkOnPage(t *testing.T) {
	html := `<a href="https://acme.wd1.myworkdayjobs.com/Careers/job/x/Eng_JR-1">Apply</a>`
	src, board, _, ok := resolver(html, nil).Resolve(context.Background(), "https://acme.com/jobs")
	if !ok || src != "workday" || board != "acme.wd1.myworkdayjobs.com/Careers" {
		t.Errorf("(%q,%q,%v), want (workday, acme.wd1.myworkdayjobs.com/Careers, true)", src, board, ok)
	}
}

func TestResolveRejectsUnsupportedAts(t *testing.T) {
	// Eightfold's board needs a tenant domain no careers link spells out — a page exposing only
	// such a link resolves nothing.
	html := `<a href="https://acme.eightfold.ai/careers">Apply</a>`
	if _, _, _, ok := resolver(html, nil).Resolve(context.Background(), "https://acme.com/jobs"); ok {
		t.Error("ok=true for an unsupported ATS, want false")
	}
}

func TestResolveNoAtsAndFetchError(t *testing.T) {
	if _, _, _, ok := resolver("<html>no ats here</html>", nil).Resolve(context.Background(), "https://x.com"); ok {
		t.Error("ok=true for a page with no ATS, want false")
	}
	if _, _, _, ok := resolver("", errors.New("boom")).Resolve(context.Background(), "https://x.com"); ok {
		t.Error("ok=true on fetch error, want false")
	}
}

func TestResolveDetectsSelfHostedCareerSite(t *testing.T) {
	// A Radancy (TalentBrew) site on the employer's own domain: no ATS host in the URL and no
	// ATS link in the page, so steps 1 and 2 find nothing. The board is the careers host, which
	// is how radancy.yml and jobs.external_id name it.
	html := `<html><head><script src="/assets/talentbrew/app.js"></script></head></html>`
	src, board, canon, ok := resolver(html, nil).Resolve(context.Background(),
		"https://jobs.intuit.com/job/mountain-view/staff-product-manager/27595/97850406528?src=x")
	if !ok {
		t.Fatal("ok=false, want the self-hosted radancy board detected")
	}
	if src != "radancy" || board != "jobs.intuit.com" {
		t.Errorf("(source, board) = (%q, %q), want (radancy, jobs.intuit.com)", src, board)
	}
	if canon != "https://jobs.intuit.com/job/mountain-view/staff-product-manager/27595/97850406528" {
		t.Errorf("canonical = %q, want the URL without query/fragment", canon)
	}
}

func TestResolvePrefersAnEmbeddedBoardOverTheHost(t *testing.T) {
	// Step 2 still wins when the page names a real board: a careers site that embeds another
	// ATS must resolve to that board, not to its own host.
	html := `<html><body>
	  <a href="https://acme.recruitee.com/o/senior-go"></a>
	  <script src="/talentbrew/app.js"></script>
	</body></html>`
	src, board, _, ok := resolver(html, nil).Resolve(context.Background(), "https://careers.acme.com/jobs/1")
	if !ok {
		t.Fatal("ok=false, want the embedded recruitee board")
	}
	if src != "recruitee" || board != "acme" {
		t.Errorf("(source, board) = (%q, %q), want (recruitee, acme)", src, board)
	}
}
