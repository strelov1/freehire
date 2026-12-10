import type { Http } from '../api-core';
import { ApiError, toSlice } from '../api-core';
import type { Page, Slice, TechEvent, TechEventSitemapEntry } from '../api-types';

export function eventsApi({ request, requestData }: Http) {
  /** A page of upcoming events. `filters` carries the list URL's facets (built by
   *  `eventFiltersToParams`); the API ORs a repeated facet. */
  async function listEvents(filters: URLSearchParams, limit: number, offset: number): Promise<Slice<TechEvent>> {
    const params = new URLSearchParams(filters);
    params.set('limit', String(limit));
    params.set('offset', String(offset));
    return toSlice(await request<Page<TechEvent>>(`/api/v1/events?${params}`), offset);
  }

  /** One event, also once it is over (`closed_at` set). 404 when unknown.
   *
   *  `/api/v1/events/sitemap` is a static sibling of `/events/:slug`, so the slug
   *  `sitemap` answers 200 with a list rather than the 404 a missing event gives — the
   *  same trap getJob guards against. The shape check turns it into the 404 it is. */
  async function getEvent(slug: string): Promise<TechEvent> {
    const data = await requestData<TechEvent>(`/api/v1/events/${encodeURIComponent(slug)}`);
    if (!data || typeof data !== 'object' || Array.isArray(data) || !('slug' in data)) {
      throw new ApiError(404, `not an event: /events/${slug}`);
    }
    return data;
  }

  /** Every open event page's slug and last crawl time, for the sitemap. */
  async function eventSitemap(): Promise<TechEventSitemapEntry[]> {
    return requestData<TechEventSitemapEntry[]>('/api/v1/events/sitemap');
  }

  return { listEvents, getEvent, eventSitemap };
}
