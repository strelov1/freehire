import { describe, expect, it } from 'vitest';
import {
  CHECKED,
  COST_WEEKS,
  HUB_PICKS,
  HUB_ROWS,
  RIVALS,
  ROW_KEYS,
  checkedLabel,
  footnotes,
  freehireCells,
  hubFaq,
  ourFacts,
  ourText,
  rivalBySlug,
  searchCost,
  type OurText,
  type PricePoint,
  type Rival,
} from './compare';
import type { CatalogScale, PlansMatrix, PublicPrice } from './types';

const price = (interval: PublicPrice['interval'], cents: number, tier: PublicPrice['tier'] = 'pro'): PublicPrice => ({
  id: `price_${tier}_${interval}`,
  tier,
  interval,
  amount_cents: cents,
  currency: 'usd',
  default: interval === 'month',
});

const allowance = (limit: number, unlimited = false) => ({ limit, unlimited });

const plans: PlansMatrix = {
  prices: [
    price('month', 900),
    price('year', 7900),
    price('quarter', 2200),
    price('week', 300),
    price('month', 3900, 'api'),
  ],
  features: [
    { feature: 'tailor', free: allowance(0), pro: allowance(40, true), ultra: allowance(120, true) },
    { feature: 'auto-apply', free: allowance(0), pro: allowance(10), ultra: allowance(100, true) },
  ],
  enforced: [],
};

const scale: CatalogScale = {
  open_jobs: 10_364_034,
  unique_open_jobs: 9_197_085,
  companies: 1_172_325,
  sources: 501,
  ats_platforms: 188,
  telegram_channels: 97,
  computed_at: '2026-12-11T17:09:15.676048725Z',
  exact: true,
};

const live = ourFacts(plans, scale);
const blind = ourFacts(null, null);

// Every piece of prose a rival renders, for the figures freehire's live data would put in it.
function prose(rival: Rival, t: OurText): string[] {
  const verdict = rival.verdict(t);
  return [
    rival.summary,
    rival.description,
    verdict.short,
    verdict.rival,
    verdict.freehire,
    rival.together,
    rival.costNote ?? '',
    ...rival.differences(t).flatMap((d) => [d.title, d.body]),
    ...rival.rivalBetter.flatMap((d) => [d.title, d.body]),
    ...rival.faq(t).flatMap((f) => [f.question, f.answer]),
    ...Object.values(rival.cells).map((c) => c.text),
  ];
}

describe('RIVALS', () => {
  it('gives each product a unique slug that resolves back to it', () => {
    const slugs = RIVALS.map((r) => r.slug);
    expect(new Set(slugs).size).toBe(slugs.length);
    for (const rival of RIVALS) {
      expect(rival.slug).toMatch(/^[a-z0-9-]+$/);
      expect(rivalBySlug(rival.slug)).toBe(rival);
    }
    expect(rivalBySlug('linkedin')).toBeUndefined();
  });

  it('fills every row for every product', () => {
    for (const rival of RIVALS) {
      expect(Object.keys(rival.cells).sort()).toEqual([...ROW_KEYS].sort());
      for (const key of ROW_KEYS) expect(rival.cells[key].text.trim()).not.toBe('');
    }
  });

  it('backs every claim with a source, a "no" included', () => {
    for (const rival of RIVALS) {
      for (const key of ROW_KEYS) {
        const cell = rival.cells[key];
        // "No" says a product does not offer something, so it needs a page as much as an offer
        // does; "not found" is what is left when no page says either way. Open source is the
        // exception: a product that published its code would say so, and code that is not
        // there has no page to cite.
        const claims = cell.mark !== 'unknown' && key !== 'open-source';
        if (claims) expect(cell.sources?.length ?? 0, `${rival.slug} ${key}`).toBeGreaterThan(0);
      }
      for (const line of rival.costs) expect(line.sources.length, `${rival.slug} ${line.label}`).toBeGreaterThan(0);
    }
  });

  it('cites only sources it lists, and lists no source nothing cites', () => {
    for (const rival of RIVALS) {
      const cited = new Set([
        ...Object.values(rival.cells).flatMap((c) => c.sources ?? []),
        ...rival.costs.flatMap((c) => c.sources),
      ]);
      expect([...cited].sort(), rival.slug).toEqual(Object.keys(rival.sources).sort());
    }
  });

  it('points every source at an https page outside freehire', () => {
    for (const rival of RIVALS) {
      for (const source of Object.values(rival.sources)) {
        const url = new URL(source.url);
        expect(url.protocol).toBe('https:');
        expect(url.hostname).not.toMatch(/freehire/);
        expect(source.note.trim()).not.toBe('');
      }
    }
  });

  it('says where each product is better, not only where freehire is', () => {
    for (const rival of RIVALS) {
      expect(rival.rivalBetter.length, rival.slug).toBeGreaterThanOrEqual(2);
      expect(rival.differences(ourText(live)).length, rival.slug).toBeGreaterThanOrEqual(3);
    }
  });

  it('answers at least three distinct questions on each page', () => {
    for (const rival of RIVALS) {
      for (const t of [ourText(live), ourText(blind)]) {
        const faq = rival.faq(t);
        expect(faq.length).toBeGreaterThanOrEqual(3);
        expect(new Set(faq.map((f) => f.question)).size).toBe(faq.length);
        for (const f of faq) expect(f.answer.trim()).not.toBe('');
      }
    }
  });

  // freehire's price and allowance come from the live plan matrix. A figure typed into a
  // rival's copy would outlive the next price change, so the copy is rendered with markers
  // in their place and must contain none of today's figures.
  it('never writes freehire’s own price or allowance into the copy', () => {
    const markers: OurText = {
      pro: 'PRO',
      proPrices: 'PRO_PRICES',
      autoApply: 'AUTO_APPLY',
      jobs: 'JOBS',
      companies: 'COMPANIES',
      atsPlatforms: 'ATS',
    };
    for (const rival of RIVALS) {
      const text = prose(rival, markers).join('\n');
      for (const figure of ['$9 ', '$9)', '$3 a week', '$22', '$79', '10 applications a day', '1.1M', '9.1M']) {
        expect(text, `${rival.slug}: ${figure}`).not.toContain(figure);
      }
    }
  });
});

describe('HUB_ROWS', () => {
  it('is a subset of the rows, without repeats', () => {
    expect(new Set(HUB_ROWS).size).toBe(HUB_ROWS.length);
    for (const key of HUB_ROWS) expect(ROW_KEYS).toContain(key);
  });
});

describe('HUB_PICKS', () => {
  it('links each pick to a page that exists', () => {
    for (const pick of HUB_PICKS) if (pick.slug) expect(rivalBySlug(pick.slug), pick.need).toBeDefined();
  });
});

describe('hubFaq', () => {
  it('answers distinct questions with live and fallback figures alike', () => {
    for (const t of [ourText(live), ourText(blind)]) {
      const faq = hubFaq(t);
      expect(faq.length).toBeGreaterThanOrEqual(3);
      expect(new Set(faq.map((f) => f.question)).size).toBe(faq.length);
    }
  });
});

describe('footnotes', () => {
  it('numbers each source once, in the order the table first cites it', () => {
    for (const rival of RIVALS) {
      const { numbers, list } = footnotes(rival);
      expect(list.map((item) => item.n)).toEqual(list.map((_, i) => i + 1));
      expect(Object.keys(numbers).sort()).toEqual(Object.keys(rival.sources).sort());
    }
    const simplify = rivalBySlug('simplify');
    if (!simplify) throw new Error('simplify is one of the rivals');
    // The first row cites the sign-in redirect, so it is source 1.
    expect(footnotes(simplify).numbers.plus).toBe(1);
  });
});

describe('checkedLabel', () => {
  it('states the check date as a day, a month and a year', () => {
    expect(CHECKED).toMatch(/^\d{4}-\d{2}-\d{2}$/);
    expect(checkedLabel('2026-12-15')).toBe('15 December 2026');
  });
});

describe('ourFacts', () => {
  it('reads one Pro price per interval and the Pro auto-apply allowance', () => {
    expect(live.pro).toEqual([
      { interval: 'week', cents: 300 },
      { interval: 'month', cents: 900 },
      { interval: 'quarter', cents: 2200 },
      { interval: 'year', cents: 7900 },
    ]);
    expect(live.autoApply).toEqual({ limit: 10, unlimited: false });
    expect(live).toMatchObject({ currency: 'usd', jobs: 9_197_085, companies: 1_172_325, atsPlatforms: 188 });
  });

  it('quotes the Pro prices in one currency, leaving out a price in another', () => {
    const mixed = ourFacts(
      { ...plans, prices: [{ ...price('month', 900), currency: 'eur' }, price('week', 300)] },
      scale,
    );
    expect(mixed.pro).toEqual([{ interval: 'month', cents: 900 }]);
    expect(mixed.currency).toBe('eur');
    expect(ourText(mixed).proPrices).toBe('€9 a month');
  });

  it('treats a degraded snapshot’s zeros as unmeasured, not as none', () => {
    const degraded = ourFacts(plans, { ...scale, unique_open_jobs: 0, companies: 0, ats_platforms: 0, exact: false });
    expect(degraded).toMatchObject({ jobs: null, companies: null, atsPlatforms: null });
  });

  it('carries nothing when the plans and the snapshot could not be read', () => {
    expect(blind).toEqual({
      pro: [],
      currency: 'usd',
      autoApply: null,
      jobs: null,
      companies: null,
      atsPlatforms: null,
    });
  });
});

describe('ourText', () => {
  it('words the live figures', () => {
    expect(ourText(live)).toEqual({
      pro: 'Pro ($9 a month)',
      proPrices: '$3 a week or $9 a month',
      autoApply: '10 applications a day',
      jobs: '9.1M+',
      companies: '1.1M+',
      atsPlatforms: '188',
    });
  });

  it('falls back to words that quote no number it could not read', () => {
    expect(ourText(blind)).toEqual({
      pro: 'Pro',
      proPrices: 'listed on its pricing page',
      autoApply: 'with a daily allowance',
      jobs: '8.2M+',
      companies: '1M+',
      atsPlatforms: '180+',
    });
  });
});

describe('freehireCells', () => {
  it('quotes the live price and allowance and links every claim', () => {
    const cells = freehireCells(live);
    expect(cells.cheapest.text).toBe('Pro: $3 a week or $9 a month');
    expect(cells['auto-apply'].text).toContain('10 applications a day');
    for (const key of ROW_KEYS) expect(cells[key].href, key).toBeTruthy();
  });

  it('points at the pricing page when the price is unknown', () => {
    expect(freehireCells(blind).cheapest.text).toBe('Pro: see the pricing page');
  });
});

describe('searchCost', () => {
  const simplifyPlus: PricePoint[] = [
    { interval: 'week', cents: 1999 },
    { interval: 'month', cents: 3999 },
    { interval: 'quarter', cents: 8999 },
  ];

  it('keeps the cheapest billing period for the whole search', () => {
    expect(COST_WEEKS.map((w) => searchCost(simplifyPlus, w))).toEqual([3999, 7998, 8999]);
    expect(COST_WEEKS.map((w) => searchCost(live.pro, w))).toEqual([900, 1800, 2200]);
  });

  it('renews a short period as often as a long search needs it', () => {
    expect(searchCost([{ interval: 'week', cents: 300 }], 12)).toBe(3600);
    expect(searchCost([{ interval: 'year', cents: 14400 }], 12)).toBe(14400);
  });

  it('has nothing to add up without a price', () => {
    expect(searchCost([], 4)).toBeNull();
  });
});
