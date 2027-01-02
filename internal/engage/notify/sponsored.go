package notify

import (
	"context"
	"log"
	"net/url"
	"slices"
	"strconv"
	"time"

	"github.com/strelov1/freehire/internal/engage/sponsored"
	"github.com/strelov1/freehire/internal/search/search"
)

// sponsoredSearchTimeout bounds the extra search an email digest makes: an ad must never hold
// a delivery.
const sponsoredSearchTimeout = 5 * time.Second

// sponsoredPicks is how many paid hits the lookup asks for: a pick that is also one of
// the cards the email lists is skipped, so a second can fill the slot.
const sponsoredPicks = 2

// adConfig switches paid slots on. The zero value is off.
type adConfig struct {
	serving search.ServingReader
	key     []byte
	imp     *sponsored.Impressions
}

// WithSponsored turns on the paid job in email digests: one sponsored hit for the saved
// search's own query, linked through a click token signed with key. An empty key leaves it off.
// imp may be nil; the caller flushes it after Run.
func (r *Runner) WithSponsored(serving search.ServingReader, key []byte, imp *sponsored.Impressions) *Runner {
	r.ads = adConfig{serving: serving, key: key, imp: imp}
	return r
}

// sponsoredSlot returns the paid job for an email digest, or nil: another channel, ads off, an
// alert that is not narrowed (the unfiltered feed gets no paid slot) or a watchlist alert (it
// needs its owner's companies), nothing matching, every pick already among the cards the
// email lists (a sponsored posting that matches the query is an ordinary match too), a pick
// the subscriber's skill filters would drop from the digest itself, or any failure. It never
// fails a delivery.
func (r *Runner) sponsoredSlot(ctx context.Context, channel string, userID int64, d Digest) *SponsoredSlot {
	if channel != ChannelEmail || len(r.ads.key) == 0 || r.ads.serving == nil {
		return nil
	}
	vals, _ := url.ParseQuery(d.SearchQuery)
	if !search.Narrows(vals) || search.WantsWatchlist(vals) {
		return nil
	}
	prefix, _ := strconv.ParseBool(vals.Get("q_prefix"))
	ctx, cancel := context.WithTimeout(ctx, sponsoredSearchTimeout)
	defer cancel()
	now := r.now()
	picks, err := sponsored.Find(ctx, r.searcher, r.ads.serving, search.SearchParams{
		Query: vals.Get("q"), Prefix: prefix, AllWords: true, Filter: search.FilterFromValues(vals),
	}, sponsoredPicks, now)
	if err != nil {
		log.Printf("notify: sponsored lookup for %q: %v", d.SavedSearchName, err)
		return nil
	}
	var p sponsored.Pick
	for _, pick := range picks {
		if !slices.ContainsFunc(d.Listed(), func(j DigestJob) bool { return j.Slug == pick.Doc.PublicSlug }) {
			p = pick
			break
		}
	}
	if p.Doc.ID == 0 {
		return nil
	}
	skills, err := r.store.ListUserProfileSkillSets(ctx, []int64{userID})
	if err != nil {
		log.Printf("notify: sponsored skill filters for user %d: %v", userID, err)
		return nil
	}
	for _, sk := range skills {
		if hasAvoidedSkill(p.Doc.Skills, sk.ExcludedSkills) || !meetsSkillMatch(p.Doc.Skills, sk.Skills, minSkillMatch(vals)) {
			return nil
		}
	}
	token := sponsored.SignToken(r.ads.key, sponsored.Claims{CampaignID: p.CampaignID, JobID: p.Doc.ID, Placement: sponsored.PlacementEmail}, now)
	return &SponsoredSlot{
		Job:        DigestJob{Title: p.Doc.Title, Company: p.Doc.Company, Slug: p.Doc.PublicSlug, URL: p.Doc.URL},
		Path:       sponsored.ClickPath + token,
		CampaignID: p.CampaignID,
	}
}
