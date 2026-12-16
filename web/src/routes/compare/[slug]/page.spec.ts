import { render, screen, within } from '@testing-library/svelte';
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

import { RIVALS, ourText, rivalBySlug, type OurFacts, type Rival } from '#lib/compare.js';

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
const text = ourText(live);

function rival(slug: string): Rival {
  const found = rivalBySlug(slug);
  if (!found) throw new Error(`${slug} is not a compared product`);
  return found;
}

function renderPage(slug: string, ours: OurFacts = live) {
  return render(Page, {
    props: { data: { rival: rival(slug), ours } as unknown as PageData, params: { slug }, form: null },
  });
}

/** The amounts in a cost-table row, found by the start of its label. */
function costRow(label: RegExp): string[] {
  const row = screen.getByRole('rowheader', { name: label }).closest('tr');
  if (!row) throw new Error('a row header sits in a row');
  return within(row)
    .getAllByRole('cell')
    .map((cell) => cell.textContent?.trim() ?? '');
}

describe('/compare/[slug]', () => {
  it('opens with the verdict and says who wrote it and when the facts were read', () => {
    renderPage('simplify');
    expect(screen.getByRole('heading', { level: 1, name: 'freehire vs Simplify' })).toBeTruthy();
    expect(screen.getByText(rival('simplify').verdict(text).short)).toBeTruthy();
    expect(screen.getByText(/We make freehire, so read this as one side's account/).textContent).toContain(
      '15 December 2026',
    );
  });

  it('prices freehire from the live plans, in the table and the cost of a search', () => {
    renderPage('simplify');
    expect(screen.getByText('Pro: $3 a week or $9 a month')).toBeTruthy();
    expect(costRow(/^freehire Pro/)).toEqual(['$9', '$18', '$22']);
    expect(costRow(/^Simplify\+/)).toEqual(['$39.99', '$79.98', '$89.99']);
    expect(costRow(/^freehire, free plan/)).toEqual(['$0', '$0', '$0']);
  });

  it('leaves the Pro price out rather than guess it when the plans cannot be read', () => {
    renderPage('simplify', blind);
    expect(screen.queryByText('Pro: $3 a week or $9 a month')).toBeNull();
    expect(screen.getByText('Pro: see the pricing page')).toBeTruthy();
    expect(screen.queryByRole('rowheader', { name: /^freehire Pro/ })).toBeNull();
    expect(screen.getByText(/freehire Pro's current price is on/)).toBeTruthy();
  });

  it('links every footnote to a numbered source on the page', () => {
    const { container } = renderPage('aiapply');
    const notes = [...container.querySelectorAll<HTMLAnchorElement>('a[href^="#source-"]')];
    expect(notes.length).toBeGreaterThan(0);
    for (const note of notes) expect(container.querySelector(note.getAttribute('href') ?? '')).not.toBeNull();
    const listed = container.querySelectorAll('#sources li');
    expect(listed).toHaveLength(Object.keys(rival('aiapply').sources).length);
  });

  it.each(RIVALS.map((r) => r.slug))(
    'names the sources on /compare/%s without linking to or printing their addresses',
    (slug) => {
      const { container } = renderPage(slug);
      const outside = [...container.querySelectorAll('a[href]')]
        .map((a) => a.getAttribute('href') ?? '')
        .filter((href) => !href.startsWith('/') && !href.startsWith('#'));
      expect(outside).toEqual(['https://github.com/strelov1/freehire']);
      const sources = Object.values(rival(slug).sources);
      for (const source of sources) {
        expect(screen.getAllByText(source.title).length).toBeGreaterThan(0);
        expect(container.textContent).not.toContain(new URL(source.url).hostname.replace(/^www\./, ''));
      }
    },
  );

  it('says where the other product is better, and shows every FAQ answer', () => {
    renderPage('hiring-cafe');
    expect(screen.getByRole('heading', { level: 2, name: 'Where Hiring Cafe is better' })).toBeTruthy();
    for (const b of rival('hiring-cafe').rivalBetter) expect(screen.getByText(b.title)).toBeTruthy();
    for (const item of rival('hiring-cafe').faq(text)) {
      expect(screen.getByText(item.question)).toBeTruthy();
      expect(screen.getByText(item.answer)).toBeTruthy();
    }
  });

  it('explains a missing cost line under the table', () => {
    const { container } = renderPage('simpleapply');
    const note = rival('simpleapply').costNote ?? '';
    expect(note).not.toBe('');
    expect(container.textContent).toContain(note);
  });

  it('links the other four comparisons and the hub', () => {
    renderPage('jobright');
    const nav = screen.getByRole('navigation', { name: 'Other comparisons' });
    const hrefs = within(nav)
      .getAllByRole('link')
      .map((a) => a.getAttribute('href'));
    expect(hrefs).toEqual([
      '/compare/hiring-cafe',
      '/compare/simplify',
      '/compare/aiapply',
      '/compare/simpleapply',
      '/compare',
    ]);
  });
});
