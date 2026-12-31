import { describe, expect, it } from 'vitest';

import { ourText, type OurFacts } from '../compare';
import { API_ROWS, JOB_APIS, apiFootnotes, apiPrices, freehireApiCells, jobApisFaq } from './jobApis';

const blind: OurFacts = { pro: [], currency: 'usd', autoApply: null, jobs: null, companies: null, atsPlatforms: null };

describe('job API comparison', () => {
  it('holds every claim about another API to a source it lists', () => {
    for (const api of JOB_APIS) {
      for (const row of API_ROWS) {
        const keys = api.cells[row].sources ?? [];
        expect(keys.length, `${api.id} ${row}`).toBeGreaterThan(0);
        for (const key of keys) expect(api.sources, `${api.id} ${row}`).toHaveProperty(key);
      }
    }
  });

  it('cites every source it lists', () => {
    for (const api of JOB_APIS) {
      const cited = new Set(API_ROWS.flatMap((row) => api.cells[row].sources ?? []));
      expect([...cited].sort(), api.id).toEqual(Object.keys(api.sources).sort());
      expect(apiFootnotes(api).list).toHaveLength(cited.size);
    }
  });

  it('quotes freehire prices from the live plans', () => {
    const prices = apiPrices({
      prices: [{ id: 'a', tier: 'api', interval: 'month', amount_cents: 3900, currency: 'usd', default: true }],
      features: [],
    } as unknown as Parameters<typeof apiPrices>[0]);
    expect(prices).toEqual({ api: '$39', data: null });
    expect(freehireApiCells(prices, ourText(blind)).price.text).toContain('$39 a month');
  });

  it('quotes no price when the plans cannot be read', () => {
    const prices = apiPrices(null);
    expect(freehireApiCells(prices, ourText(blind)).price.text).not.toContain('$');
    expect(jobApisFaq(prices, ourText(blind))[0]?.answer).toContain('an API plan');
  });
});
