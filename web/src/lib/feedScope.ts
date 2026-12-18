// A scoped feed's fixed params (JobsView `scope`: a collection's facet params, a
// company page's company_slug) laid over the visitor's own filters. The server render
// and the client searches both go through here, so the two agree on what the feed is.

/** Sets each `scope` param on `params` (scope wins over the visitor's value) and drops
 *  the visitor's `<param>_exclude` and `<param>_mode` for it: an exclusion of the pinned
 *  values empties the positive filter and widens the feed past its scope, and
 *  `_mode=and` over a comma-joined pin asks for postings carrying every value at once.
 *  Mutates and returns `params`. */
export function pinScope(params: URLSearchParams, scope: Record<string, string>): URLSearchParams {
  for (const [key, value] of Object.entries(scope)) {
    params.set(key, value);
    params.delete(`${key}_exclude`);
    params.delete(`${key}_mode`);
  }
  return params;
}
