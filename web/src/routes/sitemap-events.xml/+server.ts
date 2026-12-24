import { serverApi } from '#lib/server/api.js';
import { eventSitemapPaths, retryableSitemap, urlsetXml, xmlResponse } from '#lib/sitemap.js';
import { EVENT_LANDINGS } from '#lib/techEvents.js';
import type { RequestHandler } from './$types';

// The events section's crawl path: the kind landings and every open event (/events
// itself is in the static-pages sitemap).
// One file — the open set is about a thousand pages and the API lists it in one read.
// Closed events are not here: their pages still answer, but noindex.
export const GET: RequestHandler = ({ url, fetch }) =>
  retryableSitemap(async () => {
    const events = await serverApi(fetch).eventSitemap();
    const entries = eventSitemapPaths(
      EVENT_LANDINGS.map((l) => l.path),
      events.map((e) => e.slug),
    );
    return xmlResponse(urlsetXml(entries.map(({ path, lastmod }) => ({ loc: `${url.origin}${path}`, lastmod }))));
  });
