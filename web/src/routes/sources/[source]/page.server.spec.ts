import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { SourceEntry } from '#lib/types.js';

const api = { listSources: vi.fn() };
vi.mock('#lib/server/api.js', () => ({ serverApi: () => api }));

const { load } = await import('./+page.server.js');
type LoadEvent = Parameters<typeof load>[0];

const setHeaders = vi.fn();
const run = (source: string) => load({ params: { source }, fetch, setHeaders } as unknown as LoadEvent);

const greenhouse: SourceEntry = {
  source: 'greenhouse',
  kind: 'ats',
  adapter: true,
  jobs: { open: 238_214, browsable: 165_971, measured_at: '2026-12-17T19:30:45Z' },
  health: {
    status: 'operational',
    total_boards: 9_429,
    healthy_boards: 8_940,
    cooled_boards: 489,
    last_run: '2026-12-18T12:02:11Z',
    last_success: '2026-12-18T12:02:11Z',
    ingested_total: 228_566,
  },
};
const adzuna: SourceEntry = { source: 'adzuna', kind: 'aggregator', adapter: true, jobs: null, health: null };

// The catalogue read is memoized for a minute at module level, so each case starts an hour
// after the one before it.
let hour = 0;

describe('/sources/[source] load', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    vi.useFakeTimers({ toFake: ['Date'] });
    vi.setSystemTime(Date.UTC(2026, 11, 18, hour++));
  });
  afterEach(() => vi.useRealTimers());

  it('404s a source without a page before reading anything', async () => {
    await expect(run('adzuna')).rejects.toMatchObject({ status: 404 });
    expect(api.listSources).not.toHaveBeenCalled();
  });

  it("picks the platform's entry out of the catalogue", async () => {
    api.listSources.mockResolvedValue([adzuna, greenhouse]);
    expect(await run('greenhouse')).toMatchObject({
      ats: { source: 'greenhouse', name: 'Greenhouse' },
      figures: { jobs: 165_971, boards: 9_429, paused: 489 },
    });
  });

  // A signed-in render carries the visitor's header state; the cacheControl hook labels it
  // private only when the route has not set a header of its own.
  it('leaves the cache policy to the hooks', async () => {
    api.listSources.mockResolvedValue([greenhouse]);
    await run('greenhouse');
    expect(setHeaders).not.toHaveBeenCalled();
  });

  it('serves every page from one read a minute', async () => {
    api.listSources.mockResolvedValue([greenhouse]);
    await run('greenhouse');
    // Lever is not in this catalogue: its page renders, without figures.
    expect(await run('lever')).toMatchObject({ ats: { source: 'lever' }, figures: { jobs: null, boards: null } });
    expect(api.listSources).toHaveBeenCalledTimes(1);
  });

  it('renders without figures when the catalogue cannot be read', async () => {
    api.listSources.mockRejectedValue(new Error('down'));
    expect(await run('greenhouse')).toMatchObject({
      figures: { jobs: null, boards: null, paused: null, countedAt: null, lastRead: null },
    });
  });
});
