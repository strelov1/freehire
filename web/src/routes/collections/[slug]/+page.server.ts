import { error } from '@sveltejs/kit';
import { ApiError } from '#lib/api.js';
import { serverApi, throwSearchPageError } from '#lib/server/api.js';
import { collectionBySlug, skillForCollection } from '#lib/collections.js';
import { pinScope } from '#lib/feedScope.js';
import { pageExists, pageOffset, pageWithinWindow, parsePage } from '#lib/pagination.js';
import { categoryLandingLink } from '#lib/roleLandings.js';
import type { PageServerLoad } from './$types';

const LIMIT = 20;

// Server-render a collection's landing page: the display copy plus the first page
// of its scoped feed, so the rows are in the initial HTML. An unrecognised slug is
// a 404. The collection's facet params are pinned as JobsView `scope` on the
// client, so the feed stays fixed to the collection while the visitor can still
// filter within it.
//
// The SSR search starts from the visitor's in-URL filters, then sets the
// collection's scope params on top (scope wins) — mirroring the company page — so
// a shared or reloaded filtered collection URL (e.g. ?skills=go) server-renders
// the same filtered list the hydrated JobsView shows, not the unfiltered feed.
export const load: PageServerLoad = async ({ params, url, fetch, setHeaders }) => {
  const collection = collectionBySlug(params.slug);
  if (!collection) error(404, 'Collection not found');

  const facets = pinScope(new URLSearchParams(url.searchParams), collection.params);
  // `page` addresses the feed, it is not a search facet — the API would ignore it,
  // but leaving it in the query would make it part of the cache key for nothing.
  facets.delete('page');

  // Server-render the page the URL asks for, not always the first: the <a href>
  // pagination beside the feed is what makes rows past the first twenty reachable
  // by a crawler at all, and each of those links has to render its own rows.
  // Named pageNumber, not page: the component side already binds `page` to
  // SvelteKit's navigation state, and two different `page`s in one file is a trap.
  const pageNumber = parsePage(url.searchParams);
  // Before the search: a page past the window is the costliest one the URL could
  // name, so refusing it afterwards would mean paying for it first. See FEED_WINDOW.
  if (!pageWithinWindow(pageNumber)) error(404, 'Page not found');
  const initial = await serverApi(fetch)
    .searchJobs(facets, LIMIT, pageOffset(pageNumber))
    .catch((cause: unknown) => {
      // Search validates the URL's query. A refusal is a bad request, not a broken page.
      if (cause instanceof ApiError && cause.status === 400) error(400, cause.message);
      throwSearchPageError(cause, setHeaders);
    });
  // Past the last page the matches fill there is no page, only an empty feed under
  // a self-referencing canonical. The window check above cannot see this one: page 40
  // of a listing holding thirty rows is well inside the window and still addresses
  // nothing, and only the total just fetched says so.
  if (!pageExists(pageNumber, initial.total)) error(404, 'Page not found');
  // The country map for this feed's category, where the feed pins exactly one. The
  // reverse of the link /roles/[category] carries: this page answers "show me the
  // jobs", that one answers "where are they, and what do they pay".
  const marketLink = categoryLandingLink(
    Object.keys(collection.params).length === 1 ? (collection.params.category ?? null) : null,
  );
  // The definition of this feed's subject, where the feed IS one skill. Same shape as
  // marketLink above and the third side of the same division: that link answers "where
  // are they and what do they pay", this one answers "what is it", and the page itself
  // answers "who is hiring".
  //
  // No description lookup: every canonical skill carries a glossary entry (see
  // skillDescriptions.ts), and a pinned `skills` value IS a canonical facet value, so
  // the page exists by construction. Reaching for the catalog would cost this page a
  // dynamic import it has no other reason to make.
  //
  // Resolved from the slug, NOT from `collection.params`: by the time params reach here
  // scopeParams has flattened a list-valued pin to its first value, so a feed about two
  // skills would be indistinguishable from one about the first of them. skillForCollection
  // reads the raw registry, where that difference still exists.
  const glossaryLink = skillForCollection(params.slug) ?? null;
  return { slug: params.slug, collection, initial, pageNumber, marketLink, glossaryLink };
};
