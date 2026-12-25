package kit

import (
	"bytes"
	"strings"
	"testing"

	"golang.org/x/net/html"
	"pgregory.net/rapid"
)

// The kit helpers sit under every adapter and read hostile markup, so they are the cheapest
// place to state invariants once for all of them.

var sanitizeSeeds = []string{
	"<p>Build &amp; scale.</p><script>evil()</script>",
	"&lt;p&gt;Hi&lt;/p&gt;&lt;script&gt;x()&lt;/script&gt;",
	`<a href="https://example.com">https://example.com</a> and <a href="javascript:alert(1)">x</a>`,
	"<ul><li>Go</li><li>SQL</li></ul>\nplain line\nanother",
	"<<script>script>alert(1)<</script>/script>",
	"%3Cp%3E100%25 remote%3C%2Fp%3E",
	"",
}

func FuzzSanitizeHTML(f *testing.F) {
	for _, s := range sanitizeSeeds {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, in string) { checkSanitizeHTML(t, in) })
}

// The backfill re-runs the pipeline over rows ingest already sanitized, so SanitizeHTML must be
// a fixed point after one pass, and its output must never carry an executable script.
func checkSanitizeHTML(t tb, in string) {
	once := SanitizeHTML(in)
	if twice := SanitizeHTML(once); twice != once {
		t.Fatalf("SanitizeHTML is not idempotent\n in:    %q\n once:  %q\n twice: %q", in, once, twice)
	}
	if strings.Contains(strings.ToLower(once), "<script") {
		t.Fatalf("SanitizeHTML(%q) kept a script tag: %q", in, once)
	}
}

func TestSanitizeHTMLIdempotentProperty(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		// Biased toward markup so the sanitizer's branches are reached, not just plain text.
		in := rapid.SliceOf(rapid.OneOf(
			rapid.SampledFrom([]string{"<p>", "</p>", "<br>", "<script>", "</script>", "<a href=\"https://x.io\">", "</a>", "&lt;", "&amp;", "&gt;", "<ul><li>", "</li></ul>", "\n", "<", ">", "%3C", "%"}),
			rapid.StringMatching(`[A-Za-z0-9 .:/]{0,10}`),
		)).Draw(rt, "parts")
		checkSanitizeHTML(rt, strings.Join(in, ""))
	})
}

var ldSeeds = []string{
	`{"@type":"JobPosting","title":"Engineer"}`,
	`[{"@type":"WebSite"},{"@type":"JobPosting","title":"A"}]`,
	`{"@graph":[{"@type":"Organization"},{"@type":["JobPosting"],"title":"B"}]}`,
	"{\"@type\":\"JobPosting\",\"description\":\"Line one.\nLine two.\"}",
	`[`, `{`, `null`, `"JobPosting"`, ``,
}

// JobPostingNodes reads one ld+json block of unknown shape. It returns only valid JSON values,
// and JobPostingNode is exactly its first element.
func FuzzJobPostingNodes(f *testing.F) {
	for _, s := range ldSeeds {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, raw []byte) {
		nodes := JobPostingNodes(raw)
		first, ok := JobPostingNode(raw)
		if ok != (len(nodes) > 0) {
			t.Fatalf("JobPostingNode ok=%v but JobPostingNodes returned %d nodes", ok, len(nodes))
		}
		if ok && !bytes.Equal(first, nodes[0]) {
			t.Fatalf("JobPostingNode = %s, want the first node %s", first, nodes[0])
		}
		for _, n := range nodes {
			if len(bytes.TrimSpace(n)) == 0 {
				t.Fatalf("JobPostingNodes returned an empty node for %q", raw)
			}
		}
	})
}

// LDJobPosting walks a parsed page for ld+json blocks; it must survive any markup the HTML
// parser accepts, and when it reports a posting, decoding into a struct must have succeeded.
func FuzzLDJobPosting(f *testing.F) {
	f.Add(`<html><head><script type="application/ld+json">{"@type":"JobPosting","title":"Engineer"}</script></head></html>`)
	f.Add(`<script type="application/ld+json">{"@type":"JobPosting","title":"x"</script><script type="application/ld+json">[]</script>`)
	f.Add(`<script type="application/ld+json">` + ldSeeds[3] + `</script>`)
	f.Add("")
	f.Fuzz(func(t *testing.T, page string) {
		root, err := html.Parse(strings.NewReader(page))
		if err != nil {
			t.Skip("not parseable HTML")
		}
		var p struct {
			Title string `json:"title"`
		}
		found := LDJobPosting(root, &p)
		var again struct {
			Title string `json:"title"`
		}
		if LDJobPosting(root, &again) != found || again != p {
			t.Fatalf("LDJobPosting is not deterministic for %q", page)
		}
		if !found && p.Title != "" {
			t.Fatalf("LDJobPosting reported no posting yet filled Title=%q", p.Title)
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
