package atsboard

import (
	"net/url"
	"strings"
	"testing"

	"pgregory.net/rapid"
)

// Recognize reads whatever link a user pasted or a careers page carried, so it sees any bytes.
// Beyond not panicking, it promises: a recognized link names a source, a board and a
// canonical URL; no board holds a template brace; and the answer is a pure function of the link.

var recognizeSeeds = []string{
	"https://boards.greenhouse.io/acme/jobs/123",
	"https://job-boards.greenhouse.io/acme-corp",
	"https://jobs.lever.co/scopear/4f1c2a1e-1111-4222-8333-444455556666",
	"https://jobs.lever.co/acme/4f1c2a1e%2D1111-4222-8333-444455556666?x=%",
	"https://jobs.ashbyhq.com/verge-genomics/4f1c2a1e-1111-4222-8333-444455556666?utm_source=x",
	"https://acme.recruitee.com/o/backend",
	"https://xavier.wd1.myworkdayjobs.com/en-US/XavierCareers/job/US/role_R123",
	"https://careers.smartrecruiters.com/Acme/743999-senior-dev",
	"https://acme.teamtailor.com/jobs/123-dev/apply",
	"https://apply.workable.com/acme/",
	"https://boards.greenhouse.io/${ghSlug}",
	"https://boards.greenhouse.io/{{slug}}",
	"ftp://boards.greenhouse.io/acme",
	"//boards.greenhouse.io/acme",
	"https://",
	"",
}

func checkRecognize(t tb, raw string) {
	t.Helper()
	source, board, canonical, ok := Recognize(raw)
	s2, b2, c2, ok2 := Recognize(raw)
	if source != s2 || board != b2 || canonical != c2 || ok != ok2 {
		t.Fatalf("Recognize(%q) is not deterministic", raw)
	}
	if !ok {
		if source != "" || board != "" || canonical != "" {
			t.Fatalf("Recognize(%q) = (%q, %q, %q, false): an unrecognized link must return no fields", raw, source, board, canonical)
		}
		return
	}
	if source == "" || board == "" || canonical == "" {
		t.Fatalf("Recognize(%q) = (%q, %q, %q, true): a recognized link names all three", raw, source, board, canonical)
	}
	if strings.ContainsAny(board, "{}") {
		t.Fatalf("Recognize(%q) kept a template brace in board %q", raw, board)
	}
}

func FuzzRecognize(f *testing.F) {
	for _, s := range recognizeSeeds {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, raw string) { checkRecognize(t, raw) })
}

// PostingID reads an id out of the link itself: whatever it returns is non-empty text the URL
// carries, never one made up.
func FuzzPostingID(f *testing.F) {
	for _, s := range recognizeSeeds {
		for _, src := range []string{"ashby", "lever", "greenhouse", "smartrecruiters", "teamtailor", "workday"} {
			f.Add(src, s)
		}
	}
	f.Fuzz(func(t *testing.T, source, raw string) {
		id := PostingID(source, raw)
		if id == "" || strings.Contains(raw, id) || carriesDecoded(raw, id) {
			return
		}
		t.Fatalf("PostingID(%q, %q) = %q, which the URL does not carry", source, raw, id)
	})
}

// carriesDecoded reports whether id appears in the URL's percent-decoded path or in one of
// its decoded query values. Each part is decoded on its own, so a malformed escape elsewhere
// in the URL (a stray "%" in an unrelated query value) does not hide an id the path carries.
func carriesDecoded(raw, id string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	if strings.Contains(u.Path, id) {
		return true
	}
	for _, vs := range u.Query() {
		for _, v := range vs {
			if strings.Contains(v, id) {
				return true
			}
		}
	}
	return false
}

func TestRecognizeAnyLinkProperty(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		checkRecognize(t, rapid.String().Draw(t, "link"))
	})
}

// Links assembled from real host shapes: the host decides the provider, so a known ATS host
// with an arbitrary path must stay deterministic and well-formed too.
func TestRecognizeKnownHostProperty(t *testing.T) {
	hosts := []string{
		"boards.greenhouse.io", "job-boards.greenhouse.io", "jobs.lever.co", "jobs.ashbyhq.com",
		"apply.workable.com", "x.recruitee.com", "x.wd1.myworkdayjobs.com", "x.teamtailor.com",
		"careers.smartrecruiters.com", "x.bamboohr.com", "x.breezy.hr", "x.jobs.personio.de",
	}
	rapid.Check(t, func(t *rapid.T) {
		host := rapid.SampledFrom(hosts).Draw(t, "host")
		path := rapid.StringMatching(`(/[A-Za-z0-9_.{}%-]{0,12}){0,5}/?`).Draw(t, "path")
		query := rapid.StringMatching(`(\?[a-z]{1,5}=[A-Za-z0-9-]{0,8})?`).Draw(t, "query")
		checkRecognize(t, "https://"+host+path+query)
	})
}

// tb is the slice of testing.TB that *testing.T and *rapid.T share, so one checker serves both
// the fuzz targets and the property tests.
type tb interface {
	Helper()
	Errorf(format string, args ...any)
	Fatalf(format string, args ...any)
}
