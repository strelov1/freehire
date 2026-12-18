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
vi.mock('$app/state', () => ({ page: { data: {}, url: new URL('https://freehire.me/sources/greenhouse') } }));

import { ATS_STARTERS, atsFaq, atsFigures, atsPage, type AtsFigures } from '#lib/atsPages.js';

import Page from './+page.svelte';
import type { PageData } from './$types';

const minutesAgo = (n: number) => new Date(Date.now() - n * 60_000).toISOString();

// The figures as the server load hands them over (their parsing has unit tests).
const live: AtsFigures = {
  jobs: 165_971,
  boards: 9_429,
  paused: 489,
  countedAt: minutesAgo(17 * 60),
  lastRead: minutesAgo(12),
};
// The catalogue could not be read.
const blind = atsFigures(null);

function renderPage(source: string, figures: AtsFigures = live) {
  const ats = atsPage(source);
  if (!ats) throw new Error(`${source} has no page`);
  return render(Page, { props: { data: { ats, figures } as unknown as PageData, params: { source }, form: null } });
}

describe('/sources/[source]', () => {
  it('answers with the job and board counts and when a board was last read', () => {
    renderPage('greenhouse');
    expect(
      screen.getByRole('heading', { level: 1, name: 'Search Greenhouse jobs across 9,429 company job boards' }),
    ).toBeTruthy();
    expect(screen.getByText(/^165,971 open jobs from 9,429 Greenhouse job boards, in one search/)).toBeTruthy();
    expect(screen.getByText(/We last read a Greenhouse job board 12 minutes ago\./)).toBeTruthy();
    expect(screen.getByText(/Job count taken 17 hours ago, after removing duplicates/)).toBeTruthy();
    // The count is in the heading, not the title.
    expect(document.title).toBe('Search Greenhouse jobs across company job boards | freehire');
  });

  it('opens the search pinned to the platform', () => {
    renderPage('greenhouse');
    const cta = screen.getByRole('link', { name: 'Search 165,971 Greenhouse jobs' });
    expect(cta.getAttribute('href')).toBe('/jobs?source=greenhouse');
    const starters = within(screen.getByRole('navigation', { name: 'Start from a filter' })).getAllByRole('link');
    expect(starters).toHaveLength(ATS_STARTERS.length);
    for (const link of starters) expect(link.getAttribute('href')).toMatch(/^\/jobs\?source=greenhouse&/);
    expect(screen.getByRole('link', { name: 'remote software engineer jobs on Greenhouse' }).getAttribute('href')).toBe(
      '/jobs?source=greenhouse&q=software+engineer&work_mode=remote',
    );
  });

  it('leaves out the figures it could not read rather than show a zero', () => {
    const { container } = renderPage('greenhouse', blind);
    expect(
      screen.getByRole('heading', { level: 1, name: 'Search Greenhouse jobs across company job boards' }),
    ).toBeTruthy();
    expect(screen.getByRole('link', { name: 'Search Greenhouse jobs' })).toBeTruthy();
    expect(container.textContent).not.toContain('We last read');
    expect(container.textContent).not.toContain('Job count taken');
    expect(container.textContent).not.toMatch(/\b0 open jobs|null|undefined|NaN/);
  });

  it('does not date a job count it could not show', () => {
    // The snapshot is dated, but the search index could not be measured.
    const uncounted = atsFigures({
      source: 'greenhouse',
      kind: 'ats',
      adapter: true,
      jobs: { open: 238_214, browsable: null, measured_at: minutesAgo(60) },
      health: null,
    });
    const { container } = renderPage('greenhouse', uncounted);
    expect(container.textContent).not.toContain('Job count taken');
  });

  it('names the platform hosts a site: search would use', () => {
    renderPage('greenhouse');
    expect(screen.getByText('site:job-boards.greenhouse.io "software engineer" remote')).toBeTruthy();
    expect(screen.getByText(/Pages under job-boards\.greenhouse\.io and boards\.greenhouse\.io/)).toBeTruthy();
  });

  it('shows every FAQ answer', () => {
    renderPage('workday');
    const workday = atsPage('workday');
    if (!workday) throw new Error('workday has a page');
    for (const item of atsFaq(workday, live, 'freehire.me')) {
      expect(screen.getByText(item.question)).toBeTruthy();
      expect(screen.getByText(item.answer)).toBeTruthy();
    }
  });

  it('links the other platforms and the catalogue, and nothing off the site', () => {
    const { container } = renderPage('lever');
    const nav = screen.getByRole('navigation', { name: 'Other applicant tracking systems' });
    expect(
      within(nav)
        .getAllByRole('link')
        .map((a) => a.getAttribute('href')),
    ).toEqual([
      '/sources/greenhouse',
      '/sources/ashby',
      '/sources/workday',
      '/sources/workable',
      '/sources/smartrecruiters',
      '/sources',
    ]);
    const outside = [...container.querySelectorAll('a[href]')]
      .map((a) => a.getAttribute('href') ?? '')
      .filter((href) => !href.startsWith('/'));
    expect(outside).toEqual([]);
  });
});
