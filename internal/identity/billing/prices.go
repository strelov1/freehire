package billing

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"slices"
	"sync"
	"time"
)

// PublicPrice is one thing a visitor may buy, as a pricing page needs it. The money is read
// from the provider, never from our configuration, to keep one source of truth.
type PublicPrice struct {
	ID string `json:"id"`
	// AmountCents is the smallest currency unit, as the provider stores it. The page
	// formats; nothing here rounds.
	AmountCents int64  `json:"amount_cents"`
	Currency    string `json:"currency"`
	// Interval is "week", "month", "quarter" or "year".
	Interval string `json:"interval"`
	// Default marks the price a new subscriber is sold unless they choose otherwise.
	Default bool `json:"default"`
	// Tier is which plan this price buys: "pro", "ultra", or "api"/"api_data" (see APITier).
	// It comes from the configured list the id appears in, the same thing that decides what a
	// subscription confers. A string, not plan.Tier, because this package must not import
	// internal/ai/plan.
	Tier string `json:"tier"`
	// archived is the provider's own word that the price is no longer sold. Its subscribers
	// keep paying it, so it stays configured and keeps entitling them, but it is never listed
	// or sold again (see readTiers).
	archived bool
}

// Price tier names as they travel on the wire; they match internal/ai/plan's spellings.
const (
	tierPro   = "pro"
	tierUltra = "ultra"
)

// priceCacheTTL bounds how stale a displayed price may be. The endpoint is public, so
// without a cache a crawler would turn every page view into a provider call.
const priceCacheTTL = 5 * time.Minute

// priceRetryAfter is how long a failed read is honoured, so an unreachable provider is not
// retried per request (and the webhook's rate limit is not spent). Shorter than the TTL so a
// page with no price recovers sooner.
const priceRetryAfter = 30 * time.Second

// priceCache holds the last answer and decides who fetches the next one. The lock covers
// the fields, never a provider call, or every visitor would serialise behind it.
type priceCache struct {
	mu sync.Mutex
	// until is when the held answer stops being served. Set on failure too, so an outage
	// backs off.
	until    time.Time
	entries  []PublicPrice
	fetching bool
	// sold is what each tier had on sale at its latest full read, for a checkout that cannot read
	// the provider. A tier missing here has never been read, which is not the same as an empty
	// tier: the page's list cannot tell them apart, since it omits a product whose read failed.
	sold map[string]tierRead
	// reads numbers each read as it starts (see startRead).
	reads uint64
}

// tierRead is what one read found on sale in a tier, and the number it started with.
type tierRead struct {
	seq    uint64
	onSale []PublicPrice
}

// startRead numbers a read before it asks the provider anything. Reads overlap, and the
// provider may change between them, so a read that started later is the newer answer however
// late an older one finishes.
func (p *priceCache) startRead() uint64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.reads++
	return p.reads
}

// claim reports whether this caller should refresh, and returns what is held either way.
// At most one refresh is in flight; the others get the previous answer immediately.
func (p *priceCache) claim() (entries []PublicPrice, mine bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.fetching || time.Now().Before(p.until) {
		return p.entries, false
	}
	p.fetching = true
	return p.entries, true
}

// remember records what a full read of one tier found on sale, unless a read that started
// after it has already reported: an older answer must not undo a newer retirement.
func (p *priceCache) remember(tier string, read tierRead) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.sold == nil {
		p.sold = map[string]tierRead{}
	}
	if read.seq < p.sold[tier].seq {
		return
	}
	p.sold[tier] = read
}

// lastSold is what one tier had on sale at its latest full read, however old, and whether it
// has been read at all.
func (p *priceCache) lastSold(tier string) ([]PublicPrice, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	latest, read := p.sold[tier]
	return latest.onSale, read
}

// publish stores a refresh's outcome and returns what callers should now be given.
func (p *priceCache) publish(entries []PublicPrice, err error) []PublicPrice {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.fetching = false
	if err != nil {
		p.until = time.Now().Add(priceRetryAfter)
		return p.entries
	}
	p.entries, p.until = entries, time.Now().Add(priceCacheTTL)
	return entries
}

// PublicPrices lists what may be bought, in configured order. An unreachable provider yields
// the last good answer, else an empty list, so the page shows no price rather than a wrong one.
func (s *Service) PublicPrices(ctx context.Context) []PublicPrice {
	// Stripe only: there is no store price list, so this skips the provider seam.
	if !s.cfg.Enabled() {
		return nil
	}

	held, mine := s.prices.claim()
	if !mine {
		return held
	}
	// publish clears the claim on every path, or the cache would freeze on its last answer.
	return s.prices.publish(s.fetchPrices(ctx))
}

// fetchPrices reads every configured price from the provider.
//
// All or nothing per product: a partial list looks complete. The API product is read apart
// so a mistyped API price id cannot take the Pro and Ultra prices off the page.
func (s *Service) fetchPrices(ctx context.Context) ([]PublicPrice, error) {
	out, err := s.readTiers(ctx, []priceTier{{tierPro, s.cfg.Prices}, {tierUltra, s.cfg.UltraPrices}})
	if err != nil {
		return nil, err
	}
	api, err := s.readTiers(ctx, []priceTier{{string(APITierAPI), s.cfg.APIPrices}, {string(APITierData), s.cfg.APIDataPrices}})
	if err != nil {
		log.Printf("billing: reading the API product's prices: %v (omitting them)", err)
		return out, nil
	}
	return append(out, api...), nil
}

type priceTier struct {
	tier string
	ids  []string
}

// readTiers reads one product's prices, failing as a whole on the first failure.
//
// Only the first price of each tier and interval is listed. A later one is an old price kept
// configured so its existing subscribers stay entitled at what they pay; it is not sold again.
//
// A first price the provider has archived takes its interval off sale. It still claims the
// interval, so an older price behind it is not sold in its place: the replaced prices stay
// active at the provider only because their subscribers still renew on them.
//
// Each tier read in full is remembered for checkout (see sells).
func (s *Service) readTiers(ctx context.Context, tiers []priceTier) ([]PublicPrice, error) {
	seq := s.prices.startRead()
	var out []PublicPrice
	for _, list := range tiers {
		var onSale []PublicPrice
		listed := map[string]bool{}
		for i, id := range list.ids {
			p, err := s.client.price(ctx, id)
			if err != nil {
				return nil, err
			}
			if listed[p.Interval] {
				continue
			}
			listed[p.Interval] = true
			if p.archived {
				continue
			}
			// The first of each list is that tier's default.
			p.Default = i == 0
			p.Tier = list.tier
			onSale = append(onSale, p)
		}
		s.prices.remember(list.tier, tierRead{seq: seq, onSale: onSale})
		out = append(out, onSale...)
	}
	return out, nil
}

// price reads one price from the provider, in the price's own currency. One without a fixed amount
// (a tiered one) reads as zero, not as an error: what is on sale does not depend on it.
func (c *client) price(ctx context.Context, id string) (PublicPrice, error) {
	return c.priceIn(ctx, id, "")
}

// priceIn is price as a subscription billed in this currency pays it. One price can carry a
// fixed amount per currency, and its unit_amount is only the default one. A price without a
// fixed amount in that currency is an error: the default amount, or zero, would be a wrong one.
func (c *client) priceIn(ctx context.Context, id, currency string) (PublicPrice, error) {
	path := "/prices/" + url.PathEscape(id)
	if currency != "" {
		path += "?" + url.Values{"expand[]": {"currency_options"}}.Encode()
	}
	var raw struct {
		ID              string `json:"id"`
		UnitAmount      int64  `json:"unit_amount"`
		Currency        string `json:"currency"`
		CurrencyOptions map[string]struct {
			UnitAmount int64 `json:"unit_amount"`
		} `json:"currency_options"`
		// A pointer so that only an explicit false archives: a reply without the field
		// keeps selling what is configured, as before the field was read.
		Active    *bool `json:"active"`
		Recurring struct {
			Interval      string `json:"interval"`
			IntervalCount int    `json:"interval_count"`
		} `json:"recurring"`
	}
	if err := c.do(ctx, http.MethodGet, path, nil, "", &raw); err != nil {
		return PublicPrice{}, err
	}
	if currency != "" {
		if currency != raw.Currency {
			raw.UnitAmount, raw.Currency = raw.CurrencyOptions[currency].UnitAmount, currency
		}
		if raw.UnitAmount == 0 {
			return PublicPrice{}, fmt.Errorf("billing: price %q has no fixed amount in %q", id, currency)
		}
	}
	return PublicPrice{
		ID:          raw.ID,
		AmountCents: raw.UnitAmount,
		Currency:    raw.Currency,
		Interval:    intervalName(raw.Recurring.Interval, raw.Recurring.IntervalCount),
		archived:    raw.Active != nil && !*raw.Active,
	}, nil
}

// intervalName folds Stripe's interval and count into one word. A quarter is "month" x3 in
// Stripe; left as "month" it would collide with the monthly price on the page.
func intervalName(interval string, count int) string {
	if interval == "month" && count == 3 {
		return "quarter"
	}
	return interval
}

// sells reports whether checkout may open for this price: a configured one, and not an old
// price that a newer one of the same tier and interval replaced on the page, nor one archived
// at the provider. It reads the provider, not the page's cache, which is empty while another
// request fills it. Reads overlap and need not see the provider in the order they started, so
// the price must be on sale both in its own read and in the tier's latest full read; when its
// own read fails, the latest one decides alone. So neither a failed read nor a slow one can put
// a retired price back on sale; only a tier never read yet is left to the configuration alone.
func (s *Service) sells(ctx context.Context, priceID string) bool {
	if !s.cfg.Sells(priceID) {
		return false
	}
	tier := s.cfg.listOf(priceID)
	own, err := s.readTiers(ctx, []priceTier{tier})
	latest, read := s.prices.lastSold(tier.tier)
	switch {
	case !read:
		log.Printf("billing: reading prices for checkout: %v (trusting the configuration)", err)
		return true
	case err != nil:
		log.Printf("billing: reading prices for checkout: %v (deciding from the last read)", err)
		return lists(latest, priceID)
	default:
		return lists(own, priceID) && lists(latest, priceID)
	}
}

// lists reports whether a price is among those listed.
func lists(listed []PublicPrice, priceID string) bool {
	return slices.ContainsFunc(listed, func(p PublicPrice) bool { return p.ID == priceID })
}

// listOf returns the configured list a price appears in, named as PublicPrice.Tier spells it.
func (c Config) listOf(priceID string) priceTier {
	switch {
	case slices.Contains(c.Prices, priceID):
		return priceTier{tierPro, c.Prices}
	case slices.Contains(c.UltraPrices, priceID):
		return priceTier{tierUltra, c.UltraPrices}
	case slices.Contains(c.APIPrices, priceID):
		return priceTier{string(APITierAPI), c.APIPrices}
	default:
		return priceTier{string(APITierData), c.APIDataPrices}
	}
}

// Sells reports whether this price is one we offer. Checkout asks first because the price
// comes from the browser and could otherwise name one costing nothing.
func (c Config) Sells(priceID string) bool {
	return slices.Contains(c.Prices, priceID) || slices.Contains(c.UltraPrices, priceID) ||
		slices.Contains(c.APIPrices, priceID) || slices.Contains(c.APIDataPrices, priceID)
}
