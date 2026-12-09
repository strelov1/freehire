package linkimport

import (
	"net/url"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/strelov1/freehire/internal/ingest/linksource"
	"github.com/strelov1/freehire/internal/ingest/sources"
)

// linkedInURL gates which pasted links take the LinkedIn path, so it must accept exactly the
// linkedin.com host and its subdomains, however the rest of the link is spelled.
func checkLinkedInURL(tb testing.TB, raw string) {
	tb.Helper()
	got := linkedInURL(raw)
	if got != linkedInURL(raw) {
		tb.Fatalf("linkedInURL(%q) is not deterministic", raw)
	}
	if !got {
		return
	}
	u, err := url.Parse(raw)
	if err != nil {
		tb.Fatalf("linkedInURL(%q) accepted an unparseable link", raw)
	}
	if h := strings.ToLower(u.Hostname()); h != "linkedin.com" && !strings.HasSuffix(h, ".linkedin.com") {
		tb.Fatalf("linkedInURL(%q) accepted host %q", raw, h)
	}
}

func FuzzLinkedInURL(f *testing.F) {
	for _, s := range []string{
		"https://www.linkedin.com/jobs/view/123",
		"https://LINKEDIN.com/jobs/view/123",
		"https://evil-linkedin.com/jobs/view/123",
		"https://linkedin.com.evil.io/jobs/view/123",
		"https://user@linkedin.com:443/x",
		"linkedin.com/jobs", "", "%",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, raw string) { checkLinkedInURL(t, raw) })
}

func TestLinkedInURLProperty(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		sub := rapid.SampledFrom([]string{"", "www.", "uk.", "WWW.", "evil-", "x."}).Draw(rt, "sub")
		apex := rapid.SampledFrom([]string{"linkedin.com", "LinkedIn.com", "linkedin.com.evil.io", "notlinkedin.com"}).Draw(rt, "apex")
		path := rapid.StringMatching(`(/[a-z0-9]{0,6}){0,3}`).Draw(rt, "path")
		raw := "https://" + sub + apex + path

		want := strings.EqualFold(apex, "linkedin.com") && (sub == "" || strings.HasSuffix(sub, "."))
		if got := linkedInURL(raw); got != want {
			rt.Fatalf("linkedInURL(%q) = %v, want %v", raw, got, want)
		}
	})
}

// draftFrom maps a resolved posting into the aggregate the write path stores. It copies the
// identity fields verbatim and must cope with any posting the adapters produce.
func TestDraftFromKeepsIdentityProperty(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		r := linksource.Resolved{
			Source: rapid.String().Draw(rt, "source"),
			Job: sources.Job{
				ExternalID: rapid.String().Draw(rt, "id"),
				URL:        rapid.String().Draw(rt, "url"),
				Title:      rapid.String().Draw(rt, "title"),
				Company:    rapid.String().Draw(rt, "company"),
				CompanyKey: rapid.String().Draw(rt, "key"),
				Remote:     rapid.Bool().Draw(rt, "remote"),
			},
		}
		d := draftFrom(r)
		if d.Source != r.Source || d.ExternalID != r.Job.ExternalID || d.Title != r.Job.Title ||
			d.Company != r.Job.Company || d.URL != r.Job.URL || d.Remote != r.Job.Remote {
			rt.Fatalf("draftFrom altered identity fields: %+v from %+v", d, r)
		}
		if r.Job.CompanyKey == "" && d.CanonicalCompanySlug != "" {
			rt.Fatalf("CanonicalCompanySlug %q does not follow CompanyKey %q", d.CanonicalCompanySlug, r.Job.CompanyKey)
		}
		if again := draftFrom(r); again.CanonicalCompanySlug != d.CanonicalCompanySlug {
			rt.Fatalf("draftFrom is not deterministic")
		}
	})
}
