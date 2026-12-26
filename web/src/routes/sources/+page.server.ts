import { readSources } from '#lib/server/sources.js';
import type { PageServerLoad } from './$types';

// The public /sources page reads the whole source catalogue in ONE call to our own
// public API. Best-effort: a failing read renders an "unavailable" state rather than
// erroring the route, the same contract /status keeps.
export const load: PageServerLoad = async ({ fetch, setHeaders }) => {
  // Let the CDN and the browser hold it for the same window the server does.
  setHeaders({ 'cache-control': 'public, max-age=60' });

  return { sources: await readSources(fetch) };
};
