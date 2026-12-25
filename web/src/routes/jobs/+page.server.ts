import { error } from '@sveltejs/kit';
import { ApiError } from '#lib/api.js';
import { serverApi, throwSearchPageError } from '#lib/server/api.js';
import { pageExists, pageOffset, pageWithinWindow, parsePage } from '#lib/pagination.js';
import type { PageServerLoad } from './$types';

const LIMIT = 20;

// /jobs IS the job feed. Server-render the first page of search results for the
// current URL filters, so the job rows are in the initial HTML. The URL query
// already carries the search params (q, facets, sort) in the shape the search API
// reads; `searchJobs` adds pagination. Filters/sort/"load more" then run
// client-side over the same client.
//
// The feed used to live at `/`, which is now the landing page. Every filter and
// pagination URL shared while it did still resolves — the homepage loader 301s them
// here — so this route inherits an audience that has been linking to it under the
// other path for a year.
export const load: PageServerLoad = async ({ url, fetch, request, setHeaders }) => {
  const params = new URLSearchParams(url.searchParams);
  // `page` addresses the feed rather than filtering it; the API would ignore it,
  // and leaving it in would make it part of what the client seeds its filters from.
  params.delete('page');

  // Serve the page the URL asks for, so the <a href> pagination under the feed
  // leads somewhere: each of those links has to render its own rows.
  const pageNumber = parsePage(url.searchParams);
  // Before the search, not after: a page past the window is the most expensive one
  // the URL could name, and refusing it afterwards would mean paying for it first.
  if (!pageWithinWindow(pageNumber)) error(404, 'Page not found');
  // Personal filters read the caller's history or experience bank. The cache hook
  // keeps requests carrying a session private (see #lib/httpCache).
  const personal =
    params.get('former_employers') === 'true' ||
    params.get('watchlist') === 'true' ||
    params.get('hide_seen') === 'true' ||
    (params.get('min_skill_match') !== null && params.get('sort') === 'match');
  const cookie = personal ? request.headers.get('cookie') : null;
  const initial = await serverApi(fetch, cookie)
    .searchJobs(params, LIMIT, pageOffset(pageNumber))
    .catch((cause: unknown) => {
      // Search validates the URL's query. A refusal is a bad request, not a broken page.
      if (cause instanceof ApiError && cause.status === 400) error(400, cause.message);
      throwSearchPageError(cause, setHeaders);
    });
  // See the collections loader: a page past the last one the matches fill is an
  // empty, self-canonical 200 — a soft 404 dressed as a listing. Page 1 always
  // stands, so a filter combination nothing matches still renders the feed's own
  // empty state rather than the site's 404.
  if (!pageExists(pageNumber, initial.total)) error(404, 'Page not found');
  return { initial, filterParams: params.toString(), pageNumber };
};
