import { canonicalSkills } from '#lib/skillDictionary.js';

// A scoped feed's fixed params (JobsView `scope`: a collection's facet params, a
// company page's company_slug) laid over the visitor's own filters. The server render
// and the client searches both go through here, so the two agree on what the feed is.

/** Facets whose identity the API reads case-insensitively (search.facetValue), so a
 *  visitor's `BACKEND` and a pin's `backend` name the same value there. */
const caseFoldedFacets = new Set(['category', 'regions', 'clearance_levels']);

/** Sets each `scope` param on `params` (scope wins over the visitor's value) and drops
 *  the visitor's `<param>_mode` for it: `_mode=and` over a comma-joined pin asks for
 *  postings carrying every value at once. From `<param>_exclude` only the pinned
 *  values themselves are dropped — excluding a pinned value would empty the positive
 *  filter — while exclusions of any other value keep narrowing the feed, so a shared
 *  link that excludes a different country still works on a country-pinned page.
 *  Exclusions are read from every repeated parameter, the way the browser collects
 *  them, so the server render and the client search apply the same filter.
 *  Mutates and returns `params`. */
export function pinScope(params: URLSearchParams, scope: Record<string, string>): URLSearchParams {
  for (const [key, value] of Object.entries(scope)) {
    params.set(key, value);
    const fold = caseFoldedFacets.has(key) ? (v: string) => v.trim().toLowerCase() : (v: string) => v;
    const pinned = new Set(value.split(',').map(fold));
    // Skills compare by canonical tag, as the API resolves them: an exclusion of
    // `golang` beside a `go` pin names the pinned value itself.
    const canonicalPinned = key === 'skills' ? new Set(value.split(',').flatMap((v) => canonicalSkills(v))) : null;
    const kept = params
      .getAll(`${key}_exclude`)
      .flatMap((v) => v.split(','))
      .filter(
        (v) =>
          v !== '' &&
          !pinned.has(fold(v)) &&
          !(canonicalPinned && canonicalSkills(v).some((t) => canonicalPinned.has(t))),
      );
    if (kept.length > 0) params.set(`${key}_exclude`, kept.join(','));
    else params.delete(`${key}_exclude`);
    params.delete(`${key}_mode`);
  }
  return params;
}
