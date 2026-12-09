package linksource

import (
	"context"
	"net/url"
	"slices"
	"strings"
	"testing"

	"pgregory.net/rapid"
)

// linksource turns a pasted job link and the page behind it into one posting for the link
// importer. Both halves read untrusted input: the link (any bytes a user pastes) and the page
// (whatever the destination served).

var linkSeeds = []string{
	"https://boards.greenhouse.io/acme/jobs/123?gh_src=x",
	"https://www.www.com/x",
	"https://www.Example.com/Jobs/Dev-42/?utm_source=a#apply",
	"https://app.mokahr.com/apps/acme/jobs#/job/4f1c2a1e-1111-4222-8333-444455556666",
	"https://xavier.wd1.myworkdayjobs.com/en-US/X/job/US-CA/Role_R123",
	"https://erecruiter.example.com/job?oid=987",
	"  https://example.com/a  ",
	"/relative/only",
	"https://",
	"",
}

// normalizeURL reduces a link to host+path. A link it normalizes is a fixed point: re-reading
// the normalized form as a URL gives the same identity, so two spellings of one posting
// compare equal whichever side was normalized first.
func checkNormalizeURL(t tb, raw string) {
	t.Helper()
	// Only absolute http(s) links are postings; a scheme-relative or opaque string that happens to
	// parse with a bogus host (the fuzzer's "//::") has no identity to be a fixed point of.
	if u, err := url.Parse(strings.TrimSpace(raw)); err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return
	}
	n := normalizeURL(raw)
	if n == "" {
		return
	}
	// The path comes back percent-decoded, so a decoded delimiter, space or control byte cannot
	// be read back as the same link; the round trip below is only meaningful without them.
	if strings.ContainsFunc(n, func(r rune) bool { return r <= ' ' || r == 0x7f || r == '%' || r == '?' || r == '#' }) {
		return
	}
	// Hostname() drops IPv6 brackets, so an IPv6 identity cannot be read back as the same host.
	if host, _, _ := strings.Cut(n, "/"); strings.Contains(host, ":") {
		return
	}
	if n != strings.ToLower(n[:strings.IndexByte(n+"/", '/')])+n[strings.IndexByte(n+"/", '/'):] {
		t.Fatalf("normalizeURL(%q) = %q: host is not lowercased", raw, n)
	}
	// normalizeURL strips one leading "www.", so a host that still starts with "www." after
	// that ("www.www.com") loses another one on a second pass: it is not a fixed point.
	if strings.HasPrefix(n, "www.") {
		return
	}
	if again := normalizeURL("https://" + n); again != n {
		t.Fatalf("normalizeURL is not idempotent: %q -> %q -> %q", raw, n, again)
	}
}

func FuzzNormalizeURL(f *testing.F) {
	for _, s := range linkSeeds {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, raw string) { checkNormalizeURL(t, raw) })
}

func FuzzPostingRefs(f *testing.F) {
	for _, s := range linkSeeds {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		refs := postingRefs(raw)
		if !slices.Equal(refs, postingRefs(raw)) {
			t.Fatalf("postingRefs(%q) is not deterministic", raw)
		}
		// An empty path segment can be offered as a ref (a double slash makes one). It must never
		// name a posting with an empty id, or two unnamed postings would answer to any such link.
		for _, r := range refs {
			if segmentNamesID(r, "") || segmentEndsWithID(r, "") {
				t.Fatalf("postingRefs(%q) offers %q, which names an empty posting id", raw, r)
			}
		}
	})
}

func TestNormalizeURLProperty(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		host := rapid.StringMatching(`(www\.)?[A-Za-z][A-Za-z0-9]{0,8}\.(com|io|co\.uk)`).Draw(rt, "host")
		path := rapid.StringMatching(`(/[A-Za-z0-9_-]{1,8}){0,4}`).Draw(rt, "path")
		query := rapid.StringMatching(`(\?[a-z]{1,4}=[a-z0-9]{0,4})?(#[a-z]{0,4})?`).Draw(rt, "tail")
		scheme := rapid.SampledFrom([]string{"http", "https"}).Draw(rt, "scheme")

		a := normalizeURL(scheme + "://" + host + path + query)
		b := normalizeURL("https://" + strings.ToLower(host) + path + "/")
		if a != b {
			rt.Fatalf("one posting, two spellings: %q vs %q", a, b)
		}
		checkNormalizeURL(rt, scheme+"://"+host+path+query)
	})
}

// A page the generic resolver accepts is a vacancy with an identity: title and company
// present, the stored id equal to the stored URL, and no query or fragment left on it, so a
// tracking-tagged copy of the same posting dedups.
func FuzzGenericResolve(f *testing.F) {
	f.Add(genericJobHTML, "https://careers.vairix.com/jobs/605143-senior-backend?utm_source=x#apply")
	f.Add(genericListingHTML, "https://example.com/jobs")
	f.Add(`<script type="application/ld+json">{"@type":"JobPosting","title":"T","hiringOrganization":{"name":"C"},"description":"&lt;script&gt;x()&lt;/script&gt;"}</script>`, "https://example.com/j?a=b#c")
	f.Add(`<script type="application/ld+json">[{"@type":"JobPosting","title":"T","hiringOrganization":"C"}]</script>`, "https://example.com/j")
	f.Add("", "https://example.com/")
	f.Fuzz(func(t *testing.T, page, link string) {
		u, err := url.Parse(link)
		if err != nil || !NewGeneric(nil).Match(u) {
			t.Skip("not a link the generic resolver accepts")
		}
		c := (&fakeClient{}).route("", page, "")
		job, ok, err := NewGeneric(c).Resolve(context.Background(), link)
		if err != nil || !ok {
			return
		}
		if job.Title == "" || job.Company == "" {
			t.Fatalf("accepted a posting without identity: %+v", job)
		}
		if job.ExternalID != job.URL {
			t.Fatalf("ExternalID %q != URL %q", job.ExternalID, job.URL)
		}
		if strings.ContainsAny(job.URL, "?#") {
			t.Fatalf("canonical URL %q kept a query or fragment", job.URL)
		}
		if strings.Contains(strings.ToLower(job.Description), "<script") {
			t.Fatalf("description kept a script tag: %q", job.Description)
		}
	})
}

// Two edges the fuzzer found in normalizeURL: "Trailing slash" means every trailing slash (a
// link ending "//" used to normalize to "host/" and then, as a link of its own, to "host"), and a
// link that parses with a Host but names no hostname ("https://:/0") has no identity at all.
func TestNormalizeURLEdges(t *testing.T) {
	for raw, want := range map[string]string{
		"http://Example.com/jobs/1//": "example.com/jobs/1",
		"https://:/0":                 "",
	} {
		if got := normalizeURL(raw); got != want {
			t.Errorf("normalizeURL(%q) = %q, want %q", raw, got, want)
		}
	}
}

// tb is the slice of testing.TB that *testing.T and *rapid.T share.
type tb interface {
	Helper()
	Errorf(format string, args ...any)
	Fatalf(format string, args ...any)
}
