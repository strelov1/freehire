import { API_INTERNAL_URL, SSR_API_TIMEOUT_MS } from '$app/env/private';
import { error, type RequestEvent } from '@sveltejs/kit';
import { ApiError, createApi } from '#lib/api.js';
import { isSearchBusy, SEARCH_BUSY_PAGE_MESSAGE } from '#lib/transientNoise.js';
import { withDailyFacetCache, withFacetCache } from './facetCache.js';
import { rethrowUpstream } from './upstream.js';

/** Build an API client for use inside a SvelteKit server `load` or endpoint.
 *  Pass the event's `fetch`, and the incoming request's `cookie` header for any
 *  authenticated call (e.g. `/me`, `/my/*`).
 *
 *  In production set `API_INTERNAL_URL` to the Go service origin (e.g.
 *  `http://app:8080`) so server-to-server calls reach the backend directly — a
 *  relative `/api` would hit this Node server, which has no such route. In dev
 *  it defaults to relative URLs, which the Vite proxy forwards to the backend.
 *
 *  With an absolute base URL, `event.fetch` does not forward the request's
 *  cookies, so the session cookie is forwarded explicitly when provided. Public
 *  reads can omit it. */
export function serverApi(fetchImpl: typeof fetch, cookie?: string | null) {
  const api = createApi(fetchImpl, API_INTERNAL_URL ?? '', cookie ? { cookie } : {}, timeoutMs());
  // Facet counts are public and identical for every visitor, so renders share them for a
  // while instead of each asking the API (see facetCache). `facetCountsDaily` holds them
  // for a day, for the expensive, slow-moving skills distribution only.
  return {
    ...api,
    facetCounts: withFacetCache(api.facetCounts),
    facetCountsDaily: withDailyFacetCache(api.facetCounts),
  };
}

export function throwSearchPageError(cause: unknown, setHeaders: RequestEvent['setHeaders']): never {
  if (isSearchBusy(cause)) {
    setHeaders({ 'retry-after': '10' });
    error(503, SEARCH_BUSY_PAGE_MESSAGE);
  }
  if (cause instanceof ApiError && (cause.status === 503 || cause.status === 504)) rethrowUpstream(cause);
  throw cause;
}

/** How long a server-side API call may take before it is aborted. Every SSR call is
 *  a page waiting to render, so this is deliberately far below nginx's 60s
 *  `proxy_read_timeout`: a `load` that outlives that deadline has already lost its
 *  reader, and left unbounded it holds its socket open indefinitely. Enough such
 *  sockets fill the accept queue and the SSR process stops answering at all — the
 *  outage of 2026-08-01, where nginx returned 504 while the node held 499 sockets in
 *  CLOSE-WAIT. `SSR_API_TIMEOUT_MS` overrides it if a slow endpoint ever needs room. */
const DEFAULT_TIMEOUT_MS = 10_000;

/** The same deadline, for a server-side caller that does not go through `createApi` — the
 *  OJCP manifest proxy, which forwards one raw JSON document rather than calling a typed
 *  endpoint. Exported so there is one figure rather than two that drift. */
export function ssrTimeoutMs(): number {
  return timeoutMs();
}

function timeoutMs(): number {
  const configured = Number(SSR_API_TIMEOUT_MS);
  return Number.isFinite(configured) && configured > 0 ? configured : DEFAULT_TIMEOUT_MS;
}
