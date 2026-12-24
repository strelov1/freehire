import { isHttpError } from '@sveltejs/kit';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { ApiError } from '#lib/api.js';
import { SEARCH_BUSY_PAGE_MESSAGE } from '#lib/transientNoise.js';

const { searchJobs } = vi.hoisted(() => ({ searchJobs: vi.fn() }));
vi.mock('$app/env/private', () => ({}));
vi.mock('#lib/server/api.js', async (importOriginal) => ({
  ...(await importOriginal<typeof import('#lib/server/api.js')>()),
  serverApi: () => ({ searchJobs }),
}));

const { load } = await import('./+page.server');

const setHeaders = vi.fn();
const run = async (slug = 'backend', query = '') =>
  load({
    params: { slug },
    url: new URL(`https://x/collections/${slug}${query}`),
    fetch,
    setHeaders,
  } as unknown as Parameters<typeof load>[0]);

beforeEach(() => vi.clearAllMocks());

describe('collection page load', () => {
  it('returns the first page of jobs', async () => {
    const initial = { items: [], total: 0 };
    searchJobs.mockResolvedValue(initial);

    await expect(run()).resolves.toMatchObject({ slug: 'backend', initial, pageNumber: 1 });
  });

  it('answers 404 for an unknown collection without searching', async () => {
    await expect(run('no-such-collection')).rejects.toMatchObject({ status: 404 });
    expect(searchJobs).not.toHaveBeenCalled();
  });

  it('answers 404 for a page past the last one', async () => {
    searchJobs.mockResolvedValue({ items: [], total: 30 });

    await expect(run('backend', '?page=40')).rejects.toMatchObject({ status: 404 });
  });

  it('shows the busy page with Retry-After when search is busy', async () => {
    searchJobs.mockRejectedValue(new ApiError(503, 'search is busy, try again shortly'));

    await expect(run()).rejects.toMatchObject({ status: 503, body: { message: SEARCH_BUSY_PAGE_MESSAGE } });
    expect(setHeaders).toHaveBeenCalledWith({ 'retry-after': '10' });
  });

  it.each([
    [504, 'API timed out'],
    [400, 'unknown filter'],
  ])('answers a %i from search with the same status', async (status, message) => {
    searchJobs.mockRejectedValue(new ApiError(status, message));

    const outcome = await run().catch((e: unknown) => e);
    expect(isHttpError(outcome, status)).toBe(true);
  });

  it('rethrows an unexpected error', async () => {
    const failure = new Error('boom');
    searchJobs.mockRejectedValue(failure);

    await expect(run()).rejects.toBe(failure);
  });
});
