import { describe, expect, it, vi } from 'vitest';
import { ApiError } from '#lib/api.js';
import { SEARCH_BUSY_PAGE_MESSAGE } from '#lib/transientNoise.js';

vi.mock('$app/env/private', () => ({ API_INTERNAL_URL: undefined, SSR_API_TIMEOUT_MS: undefined }));

const { load } = await import('../routes/jobs/+page.server');
type LoadEvent = Parameters<typeof load>[0];

function event(query: string, fetchImpl: typeof fetch, init?: { search?: string; headers?: HeadersInit }): LoadEvent {
  const url = new URL('https://freehire.test/jobs');
  if (init?.search) url.search = init.search;
  else url.searchParams.set('q', query);
  const setHeaders: LoadEvent['setHeaders'] = vi.fn();
  return { url, fetch: fetchImpl, request: new Request(url, { headers: init?.headers }), setHeaders } as LoadEvent;
}

describe('jobs page search validation', () => {
  it('returns a SvelteKit 400 with the search validation message', async () => {
    const fetchImpl = vi
      .fn<typeof fetch>()
      .mockResolvedValue(Response.json({ error: 'q has more than 5 OR alternatives' }, { status: 400 }));

    await expect(load(event('go OR rust OR java OR python OR ruby OR kotlin', fetchImpl))).rejects.toMatchObject({
      status: 400,
      body: { message: 'q has more than 5 OR alternatives' },
    });
    expect(fetchImpl).toHaveBeenCalledOnce();
  });

  it('keeps genuine upstream faults unexpected', async () => {
    const fetchImpl = vi
      .fn<typeof fetch>()
      .mockResolvedValue(Response.json({ error: 'internal server error' }, { status: 500 }));

    await expect(load(event('go', fetchImpl))).rejects.toBeInstanceOf(ApiError);
  });

  it('returns a retryable 503 when the search API is busy', async () => {
    const fetchImpl = vi
      .fn<typeof fetch>()
      .mockResolvedValue(Response.json({ error: 'search is busy, try again shortly' }, { status: 503 }));
    const page = event('go', fetchImpl);

    await expect(load(page)).rejects.toMatchObject({ status: 503, body: { message: SEARCH_BUSY_PAGE_MESSAGE } });
    expect(page.setHeaders).toHaveBeenCalledExactlyOnceWith({ 'retry-after': '10' });
  });

  it('keeps any other search 503 a reportable outage without a retry hint', async () => {
    const fetchImpl = vi
      .fn<typeof fetch>()
      .mockResolvedValue(Response.json({ error: 'search is not available' }, { status: 503 }));
    const page = event('go', fetchImpl);

    await expect(load(page)).rejects.toMatchObject({ status: 503, body: { message: 'Service unavailable' } });
    expect(page.setHeaders).not.toHaveBeenCalled();
  });

  it('still renders valid search results with their filters', async () => {
    const fetchImpl = vi.fn<typeof fetch>().mockResolvedValue(Response.json({ data: [], meta: { total: 0 } }));

    await expect(load(event('go OR rust', fetchImpl))).resolves.toMatchObject({
      initial: { items: [], total: 0 },
      filterParams: 'q=go+OR+rust',
      pageNumber: 1,
    });
  });
});

describe('jobs page session forwarding', () => {
  async function cookieSentFor(search: string, headers: HeadersInit) {
    let cookie: string | null = null;
    const fetchImpl: typeof fetch = async (input, init) => {
      cookie = new Headers(input instanceof Request ? input.headers : init?.headers).get('cookie');
      return Response.json({ data: [], meta: { total: 0 } });
    };
    await load(event('', fetchImpl, { search, headers }));
    return cookie;
  }

  it.each(['sort=match', 'sort=match&min_skill_match=70', 'hide_seen=true'])(
    'forwards the session cookie for %s',
    async (search) => {
      expect(await cookieSentFor(search, { cookie: 'session=abc' })).toBe('session=abc');
    },
  );

  it('keeps the session off a request that reads nothing personal', async () => {
    expect(await cookieSentFor('sort=posted_at', { cookie: 'session=abc' })).toBeNull();
  });
});
