// A scoped feed's fixed params (JobsView `scope`: a collection's facet params, a
// company page's company_slug) laid over the visitor's own filters. The server render
// and the client searches both go through here, so the two agree on what the feed is.

/** Sets each `scope` param on `params` (scope wins over the visitor's value) and drops
 *  the visitor's `<param>_mode` for it: `_mode=and` over a comma-joined pin asks for
 *  postings carrying every value at once. From `<param>_exclude` only the pinned
 *  values themselves are dropped — excluding a pinned value would empty the positive
 *  filter — while exclusions of any other value keep narrowing the feed, so a shared
 *  link that excludes a different country still works on a country-pinned page.
 *  Mutates and returns `params`. */
export function pinScope(params: URLSearchParams, scope: Record<string, string>): URLSearchParams {
  for (const [key, value] of Object.entries(scope)) {
    params.set(key, value);
    const pinned = value.split(',');
    const kept = (params.get(`${key}_exclude`)?.split(',') ?? []).filter((v) => v !== '' && !pinned.includes(v));
    if (kept.length > 0) params.set(`${key}_exclude`, kept.join(','));
    else params.delete(`${key}_exclude`);
    params.delete(`${key}_mode`);
  }
  return params;
}
