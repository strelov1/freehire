package jobview

import (
	"github.com/strelov1/freehire/internal/job/job"
	"github.com/strelov1/freehire/internal/job/outboundurl"
	"github.com/strelov1/freehire/internal/platform/db"
)

// RowDestination is where the click redirect sends a visitor for a stored job: the
// application destination, "" when the job takes applications on freehire itself.
func RowDestination(r db.Job) string {
	return applicationDestination(job.Fields{Source: r.Source, ExternalID: r.ExternalID, URL: r.URL, ApplicationURL: r.ApplicationUrl})
}

func applyURL(f job.Fields) string {
	// The click redirect refuses a private job (its owner is not known there), so the owner's own link stays direct.
	if f.Private || applicationDestination(f) == "" {
		return ""
	}
	return outboundurl.ApplyURL(f.PublicSlug, outboundurl.SrcWeb)
}

// ApplyURLFor is the click redirect for a surface other than the web, which ApplyURL already
// serves: "" wherever ApplyURL is (no employer destination, a private job), so the rule
// lives in applyURL alone. A search document indexed before apply_url existed has none
// until it is reindexed. The public REST API keeps src=web: its anonymous callers look like
// the SPA's.
func (j Job) ApplyURLFor(src outboundurl.Src) string {
	if j.ApplyURL == "" {
		return ""
	}
	return outboundurl.ApplyURL(j.PublicSlug, src)
}

func applicationDestination(f job.Fields) string {
	if job.IsDirectApply(f.Source, f.ExternalID) {
		return ""
	}
	if f.ApplicationURL != "" {
		return f.ApplicationURL
	}
	return f.URL
}

func originalPosting(f job.Fields) string {
	// Cerulean credits link to its listing with FreeHire’s referral tags, even when
	// a separate application destination has been verified.
	if f.Source == "cerulean" {
		return outboundurl.CeruleanReferralURL(f.URL)
	}
	if f.ApplicationURL == "" || f.ApplicationURL == f.URL || job.IsDirectApply(f.Source, f.ExternalID) {
		return ""
	}
	return outboundurl.Tag(f.URL)
}

// PublicSourceURL is the board's original listing when its attribution terms require a
// public link. Never expose a separately resolved employer application destination.
func (j Job) PublicSourceURL() string {
	if j.Source == "cerulean" {
		return outboundurl.CeruleanReferralURL(j.SourceURL)
	}
	return ""
}

// HideOrigin drops the employer's own links (URL, SourceURL) from a job served on a public
// surface: only the paid API plans' /data/jobs endpoints serve them. ApplyURL, the click
// redirect that forwards to the same page, stays, so every surface still links out. A job
// without a redirect (a private job read by its owner, a direct-apply vacancy) keeps URL,
// its only link. An Adzuna job keeps them too: its url is Adzuna's own page, not the
// employer's, and the attribution Adzuna's terms require names that page's local domain.
// Cerulean requires the original listing for attribution. Only SourceURL is public.
func (j *Job) HideOrigin() {
	if j.ApplyURL != "" && j.Source != "adzuna" {
		j.URL = ""
		j.SourceURL = j.PublicSourceURL()
	}
}
