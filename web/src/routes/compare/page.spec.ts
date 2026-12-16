import { render, screen } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';

vi.mock('$app/paths', () => ({
  // Fills a route's [params] the way SvelteKit does, so hrefs read as real paths.
  resolve: (path: string, params: Record<string, string> = {}) => {
    const filled = path.replace(/\[(\w+)\]/g, (_, key: string) => params[key] ?? '');
    return filled.startsWith('/') ? filled : `/${filled}`;
  },
  base: '',
  assets: '',
}));

import { RIVALS, hubFaq, ourText, type OurFacts } from '#lib/compare.js';

import Page from './+page.svelte';
import type { PageData } from './$types';

// freehire's figures as the server load hands them over (its parsing has unit tests).
const live: OurFacts = {
  pro: [
    { interval: 'week', cents: 300 },
    { interval: 'month', cents: 900 },
    { interval: 'quarter', cents: 2200 },
    { interval: 'year', cents: 7900 },
  ],
  currency: 'usd',
  autoApply: { limit: 10, unlimited: false },
  jobs: 9_197_085,
  companies: 1_172_325,
  atsPlatforms: 188,
};
// Neither the plans nor the catalogue could be read.
const blind: OurFacts = { pro: [], currency: 'usd', autoApply: null, jobs: null, companies: null, atsPlatforms: null };

function renderHub(ours: OurFacts = live) {
  return render(Page, { props: { data: { ours } as unknown as PageData, params: {}, form: null } });
}

describe('/compare', () => {
  it('puts all six products in one table, each heading linking to its comparison', () => {
    renderHub();
    const headings = screen.getAllByRole('columnheader').map((th) => th.textContent?.trim());
    expect(headings).toEqual(['Feature', 'freehire', ...RIVALS.map((r) => r.name)]);
    for (const rival of RIVALS) {
      expect(screen.getByRole('link', { name: rival.name }).getAttribute('href')).toBe(`/compare/${rival.slug}`);
    }
  });

  it('prices freehire from the live plans and counts its live catalogue', () => {
    renderHub();
    expect(screen.getByText('Pro: $3 a week or $9 a month')).toBeTruthy();
    expect(screen.getByRole('link', { name: 'Search 9.1M+ jobs' })).toBeTruthy();
  });

  it('points to the pricing page rather than guess a price it could not read', () => {
    renderHub(blind);
    expect(screen.getByText('Pro: see the pricing page')).toBeTruthy();
    expect(screen.queryByText(/\$9 a month/)).toBeNull();
  });

  it('keeps each product’s footnotes pointing at its own source list', () => {
    const { container } = renderHub();
    const notes = [...container.querySelectorAll<HTMLAnchorElement>('a[href^="#source-"]')];
    expect(notes.length).toBeGreaterThan(0);
    for (const note of notes) expect(container.querySelector(note.getAttribute('href') ?? '')).not.toBeNull();
    for (const rival of RIVALS) {
      expect(container.querySelectorAll(`[id^="source-${rival.slug}-"]`)).toHaveLength(
        Object.keys(rival.sources).length,
      );
    }
  });

  it('names its sources without linking to or printing their addresses', () => {
    const { container } = renderHub();
    const outside = [...container.querySelectorAll('a[href]')]
      .map((a) => a.getAttribute('href') ?? '')
      .filter((href) => !href.startsWith('/') && !href.startsWith('#'));
    expect(outside).toEqual(['https://github.com/strelov1/freehire']);
    for (const source of RIVALS.flatMap((rival) => Object.values(rival.sources))) {
      expect(container.textContent).not.toContain(new URL(source.url).hostname.replace(/^www\./, ''));
    }
  });

  it('says who wrote it and shows every FAQ answer', () => {
    renderHub();
    expect(screen.getByText(/We make freehire, so read this as one side's account/).textContent).toContain(
      '15 December 2026',
    );
    for (const item of hubFaq(ourText(live))) {
      expect(screen.getByText(item.question)).toBeTruthy();
      expect(screen.getByText(item.answer)).toBeTruthy();
    }
  });
});
