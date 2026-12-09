package atsdetect

import (
	"testing"

	"pgregory.net/rapid"

	"github.com/strelov1/freehire/internal/ingest/atsboard"
)

// Detect and DetectSelfHosted scan a fetched careers page, which is whatever the employer's
// server sent. They promise: no panic, a deterministic answer, and a found board that names a
// provider and a slug. FromURL promises it is exactly atsboard.Recognize's board view.

var detectSeeds = []string{
	`<a href="https://boards.greenhouse.io/acme">Careers</a>`,
	`<script src="https://boards.greenhouse.io/embed/job_board/js?for=acme"></script>`,
	`fetch("https://job-boards.greenhouse.io/acme-corp/jobs")`,
	`<a href="https://jobs.lever.co/scopear/">Jobs</a>`,
	`window.location='https://jobs.ashbyhq.com/verge-genomics'`,
	`<a href="https://xavier.wd1.myworkdayjobs.com/en-US/XavierCareers/job/US/role_R123">Apply</a>`,
	`<script src="https://boards.greenhouse.io/embed/job_board/js"></script>`,
	`<meta property="og:url" content="https://career.medius.com/"><div data-teamtailor></div>`,
	`<html><body>We are hiring! Email us.</body></html>`,
	``,
}

func checkDetect(t tb, page string) {
	t.Helper()
	p, s, ok := Detect(page)
	p2, s2, ok2 := Detect(page)
	if p != p2 || s != s2 || ok != ok2 {
		t.Fatalf("Detect is not deterministic for %q", page)
	}
	if ok && (p == "" || s == "") {
		t.Fatalf("Detect(%q) = (%q, %q, true): a found board names provider and slug", page, p, s)
	}
	if !ok && (p != "" || s != "") {
		t.Fatalf("Detect(%q) = (%q, %q, false): nothing found must return nothing", page, p, s)
	}
}

func FuzzDetect(f *testing.F) {
	for _, s := range detectSeeds {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, page string) { checkDetect(t, page) })
}

func FuzzDetectSelfHosted(f *testing.F) {
	for _, s := range detectSeeds {
		f.Add(s, "careers.example.com")
		f.Add(s, "WWW.Example.COM")
	}
	f.Add("", "")
	f.Fuzz(func(t *testing.T, page, host string) {
		p, b, ok := DetectSelfHosted(page, host)
		p2, b2, ok2 := DetectSelfHosted(page, host)
		if p != p2 || b != b2 || ok != ok2 {
			t.Fatalf("DetectSelfHosted is not deterministic")
		}
		if ok && (p == "" || b == "") {
			t.Fatalf("DetectSelfHosted = (%q, %q, true): a found board names provider and board", p, b)
		}
	})
}

func FuzzFromURL(f *testing.F) {
	for _, s := range detectSeeds {
		f.Add(s)
	}
	f.Add("https://boards.greenhouse.io/acme/jobs/1")
	f.Add("https://acme.recruitee.com/o/x")
	f.Fuzz(func(t *testing.T, raw string) {
		p, b, ok := FromURL(raw)
		src, brd, _, found := atsboard.Recognize(raw)
		if p != src || b != brd || ok != found {
			t.Fatalf("FromURL(%q) = (%q, %q, %v) disagrees with atsboard.Recognize = (%q, %q, %v)", raw, p, b, ok, src, brd, found)
		}
	})
}

func TestDetectAnyPageProperty(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		checkDetect(t, rapid.String().Draw(t, "page"))
	})
}

// A board link embedded anywhere in markup is found regardless of the noise around it, and
// the noise before it never changes which board a lone link names.
func TestDetectFindsEmbeddedBoardProperty(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		slug := rapid.StringMatching(`[a-z][a-z0-9-]{2,14}[a-z0-9]`).Draw(t, "slug")
		link := "https://jobs.lever.co/" + slug
		before := rapid.StringMatching(`[A-Za-z0-9 <>/=.\n]{0,40}`).Draw(t, "before")
		after := rapid.StringMatching(`[A-Za-z0-9 <>/=.\n]{0,40}`).Draw(t, "after")

		p, s, ok := Detect(before + `<a href="` + link + `">` + after)
		wantP, wantS, wantOK := Detect(`<a href="` + link + `">`)
		if !wantOK {
			t.Skip("slug is reserved")
		}
		if p != wantP || s != wantS || !ok {
			t.Fatalf("surrounding noise changed the detection: got (%q, %q, %v), want (%q, %q)", p, s, ok, wantP, wantS)
		}
	})
}

// tb is the slice of testing.TB that *testing.T and *rapid.T share, so one checker serves both
// the fuzz targets and the property tests.
type tb interface {
	Helper()
	Errorf(format string, args ...any)
	Fatalf(format string, args ...any)
}
