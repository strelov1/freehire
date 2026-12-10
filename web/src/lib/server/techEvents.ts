import { error } from '@sveltejs/kit';
import { serverApi } from '#lib/server/api.js';
import { rethrowUpstream } from '#lib/server/upstream.js';
import { PAGE_SIZE, pageExists, pageOffset, pageWithinWindow, parsePage } from '#lib/pagination.js';
import { eventFiltersFromParams, eventFiltersToParams, type EventKind } from '#lib/techEvents.js';

/** The `load` behind /events and every kind landing under it: one server-rendered
 *  page of events for the URL's filters. A landing passes its `kind`, which replaces
 *  whatever kind the query string names — the path is the kind there.
 *
 *  Page refusals mirror the companies directory: past the window before searching,
 *  past the last filled page after, so neither renders an empty self-canonical page. */
export async function loadEventList({ url, fetch }: { url: URL; fetch: typeof globalThis.fetch }, kind?: EventKind) {
  const filters = eventFiltersFromParams(url.searchParams);
  if (kind) filters.kind = [kind];
  const pageNumber = parsePage(url.searchParams);
  if (!pageWithinWindow(pageNumber)) error(404, 'Page not found');

  let slice;
  try {
    slice = await serverApi(fetch).listEvents(eventFiltersToParams(filters), PAGE_SIZE, pageOffset(pageNumber));
  } catch (e) {
    rethrowUpstream(e);
  }
  if (!pageExists(pageNumber, slice.total)) error(404, 'Page not found');

  return { events: slice.items, total: slice.total ?? 0, filters, pageNumber };
}
