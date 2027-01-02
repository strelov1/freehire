import { fireEvent, render, screen } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import type { SourceEntry } from '#lib/types.js';
import SourceCatalog from './SourceCatalog.svelte';

vi.mock('$app/state', () => ({ page: { data: {}, url: new URL('http://localhost/') } }));
vi.mock('$app/paths', () => ({
  // Fills a route's [params] the way SvelteKit does, so hrefs read as real paths.
  resolve: (path: string, params: Record<string, string> = {}) =>
    path.replace(/\[(\w+)\]/g, (_, key: string) => params[key] ?? ''),
  base: '',
  assets: '',
}));

function entry(over: Partial<SourceEntry> & { source: string }): SourceEntry {
  return {
    kind: 'ats',
    adapter: true,
    jobs: null,
    health: null,
    ...over,
  };
}

const greenhouse = entry({
  source: 'greenhouse',
  kind: 'ats',
  jobs: { open: 1200, browsable: 900, measured_at: '2026-09-16T04:00:00Z' },
  health: {
    status: 'operational',
    total_boards: 900,
    healthy_boards: 900,
    cooled_boards: 0,
    last_run: '2026-09-16T05:00:00Z',
    last_success: '2026-09-16T05:00:00Z',
    ingested_total: 4321,
  },
});

const adzuna = entry({
  source: 'adzuna',
  kind: 'aggregator',
  jobs: { open: 100, browsable: 40, ats_matched: 70, ats_unmatched: 30, measured_at: '2026-09-16T04:00:00Z' },
  health: null,
});

describe('SourceCatalog', () => {
  it('links a source to its own filtered search, using the de-duplicated count', () => {
    render(SourceCatalog, { sources: [greenhouse] });

    // The number on the card and the search it opens must agree, so the label is the
    // de-duplicated 900 and never the raw 1,200.
    const link = screen.getByRole('link', { name: /900 jobs/ });
    expect(link.getAttribute('href')).toBe('/jobs?source=greenhouse');
    expect(screen.queryByText(/1,200/)).toBeNull();
  });

  it('links the name of a platform that has its own page to that page', () => {
    render(SourceCatalog, { sources: [greenhouse, adzuna] });

    expect(screen.getByRole('link', { name: 'Greenhouse' }).getAttribute('href')).toBe('/sources/greenhouse');
    expect(screen.queryByRole('link', { name: 'Adzuna' })).toBeNull();
  });

  it('never calls unmatched postings exclusive', () => {
    const { container } = render(SourceCatalog, { sources: [adzuna] });

    // The dedup pass finding no pair is the absence of evidence. The word would convert
    // that into a claim, and the claim would be quoted back at us.
    expect(container.textContent?.toLowerCase()).not.toContain('exclusive');
    expect(container.innerHTML.toLowerCase()).not.toContain('exclusive');
    expect(screen.getByText(/Of 100 postings before de-duplication/)).toBeTruthy();
    expect(screen.getByText(/70% also found on an ATS/)).toBeTruthy();
    expect(screen.getByText(/30% not matched to one/)).toBeTruthy();
  });

  it('shows no overlap figures for a source that is not an aggregator', () => {
    render(SourceCatalog, { sources: [greenhouse] });

    expect(screen.queryByText(/found on an ATS/)).toBeNull();
  });

  it('never folds an unmeasured count into the headline total as a zero', () => {
    // One unreachable Meilisearch leaves every `browsable` null. A headline reading
    // "0 jobs indexed" above cards that all say "not measured yet" is the exact
    // substitution the whole feature exists to prevent — and it is one `?? 0` away.
    const { container } = render(SourceCatalog, {
      sources: [entry({ source: 'greenhouse', jobs: null }), entry({ source: 'lever', jobs: null })],
    });

    expect(container.textContent).not.toContain('0 jobs indexed');
    expect(screen.getByText(/job counts not measured yet/)).toBeTruthy();
  });

  it('says how many sources the headline total actually covers', () => {
    render(SourceCatalog, { sources: [greenhouse, entry({ source: 'lever', jobs: null })] });

    expect(screen.getByText(/900 jobs indexed across 1 of them/)).toBeTruthy();
  });

  it('states when the counts were measured', () => {
    // The figures are a snapshot up to a few hours old. A snapshot that will not say when
    // it was taken is asking to be read as live.
    render(SourceCatalog, { sources: [greenhouse] });

    expect(screen.getByText(/counted/)).toBeTruthy();
  });

  it('never rounds a non-zero count into an absolute percentage', () => {
    // 1 posting in 100,000 is not "0% also found on an ATS", and its complement is not
    // "100% not matched to one" — the strongest form of the claim this feature refuses to
    // make in words, reached by rounding.
    render(SourceCatalog, {
      sources: [
        entry({
          source: 'adzuna',
          kind: 'aggregator',
          jobs: {
            open: 100000,
            browsable: 100000,
            ats_matched: 1,
            ats_unmatched: 99999,
            measured_at: '2026-09-16T04:00:00Z',
          },
        }),
      ],
    });

    expect(screen.getByText(/<1% also found on an ATS/)).toBeTruthy();
    expect(screen.getByText(/>99% not matched to one/)).toBeTruthy();
    expect(screen.queryByText(/100% not matched/)).toBeNull();
  });

  it('still says 100% when every posting really was matched', () => {
    render(SourceCatalog, {
      sources: [
        entry({
          source: 'adzuna',
          kind: 'aggregator',
          jobs: {
            open: 50,
            browsable: 0,
            ats_matched: 50,
            ats_unmatched: 0,
            measured_at: '2026-09-16T04:00:00Z',
          },
        }),
      ],
    });

    expect(screen.getByText(/100% also found on an ATS · 0% not matched to one/)).toBeTruthy();
  });

  it('does not call a registered adapter "not a crawl adapter"', () => {
    // `health === null` means two different things: a source that is not a crawl adapter
    // (telegram), and a registered adapter with no health record yet — which is the very
    // case the snapshot's union spine exists to cover. Conflating them puts "Greenhouse —
    // not a crawl adapter" on a public page.
    render(SourceCatalog, {
      sources: [
        entry({ source: 'greenhouse', kind: 'ats', health: null }),
        entry({ source: 'telegram', kind: 'social', adapter: false, health: null }),
      ],
    });

    expect(screen.getByText(/no crawl recorded yet/)).toBeTruthy();
    expect(screen.getByText(/not a crawl adapter/)).toBeTruthy();
  });

  it('tells an unmeasured count apart from a measured zero', () => {
    const unmeasured = entry({ source: 'lever', jobs: null });
    const empty = entry({
      source: 'ashby',
      jobs: { open: 0, browsable: 0, measured_at: '2026-09-16T04:00:00Z' },
    });

    render(SourceCatalog, { sources: [unmeasured, empty] });

    expect(screen.getByText(/not measured yet/)).toBeTruthy();
    expect(screen.getByText(/No open jobs right now/)).toBeTruthy();
  });

  it('filters in the browser and states a no-match plainly', async () => {
    render(SourceCatalog, { sources: [greenhouse, adzuna] });

    const box = screen.getByLabelText('Search sources');

    await fireEvent.input(box, { target: { value: 'adz' } });
    expect(screen.queryByText('Greenhouse')).toBeNull();
    expect(screen.getByText('Adzuna')).toBeTruthy();

    await fireEvent.input(box, { target: { value: 'nothing-matches-this' } });
    // An empty list under a group heading reads as a broken page; say it instead.
    expect(screen.getByText(/No source matches/)).toBeTruthy();
    expect(screen.queryByText('ATS platforms')).toBeNull();
  });

  it('loads logos lazily', () => {
    const { container } = render(SourceCatalog, { sources: [greenhouse] });

    // A few hundred eagerly-fetched logos would cost more than everything else on the page.
    const img = container.querySelector('img');
    expect(img?.getAttribute('loading')).toBe('lazy');
  });

  it("resolves a logo by the source's display name, not by a posting host", async () => {
    // The logo proxy resolves a BRAND from a name — its own doc comment says so. A host is
    // either a 404 (a per-tenant subdomain like jobs.smartrecruiters.com) or, worse, the
    // right image for the wrong company (an employer's own domain: bankrate.com came back
    // for greenhouse, ZEREN GROUP for successfactors). Measured against the live proxy:
    // 14 of 15 source names resolve, while hosts are about half 404 and half wrong brand.
    const { container } = render(SourceCatalog, { sources: [greenhouse] });

    const img = container.querySelector('img');
    expect(img?.getAttribute('src')).toContain('Greenhouse');
    expect(img?.getAttribute('src')).not.toContain('greenhouse.io');
  });

  it('falls back to the monogram when the logo fails to load', async () => {
    // The proxy 404s cleanly for a brand it cannot resolve. Without this the <img> stays
    // in the DOM and the browser draws its own broken-image icon — which is what shipped.
    const { container } = render(SourceCatalog, { sources: [greenhouse] });

    const img = container.querySelector('img');
    if (!img) throw new Error('no logo rendered to fail');
    await fireEvent.error(img);

    expect(container.querySelector('img')).toBeNull();
    expect(screen.getByText('G')).toBeTruthy();
  });

  it('asks the proxy for a source that has no display-label override by its title case', () => {
    // sourceLabel falls back to title case, so even an adapter nobody has written a label
    // for gets a name the proxy can resolve rather than nothing at all.
    const { container } = render(SourceCatalog, {
      sources: [entry({ source: 'recruitee', kind: 'ats' })],
    });

    expect(container.querySelector('img')?.getAttribute('src')).toContain('Recruitee');
  });

  it('renders an unavailable state rather than an empty page when the read failed', () => {
    render(SourceCatalog, { sources: null });

    expect(screen.getByText(/catalogue is unavailable/)).toBeTruthy();
    expect(screen.queryByLabelText('Search sources')).toBeNull();
  });
});
