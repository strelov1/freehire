import { error } from '@sveltejs/kit';
import { atsFigures, atsPage } from '#lib/atsPages.js';
import { serverApi } from '#lib/server/api.js';
import type { SourceEntry } from '#lib/types.js';
import type { PageServerLoad } from './$types';

// One page per applicant tracking system people search by hand (#lib/atsPages). The copy is
// fixed; the figures are the platform's entry in the same snapshot /sources renders, read on
// the server so the HTML a crawler sees carries them. Best-effort like /sources: a failed
// read renders the page without numbers rather than erroring it.
//
// The catalogue read is identical for every visitor and all six pages, and moves at the
// speed of a cron, so one read is memoized for the window /sources holds its own; a
// degraded read (null) is cached too and refreshes on the next miss.
const PAGE_TTL_MS = 60 * 1000;

let sourcesCache: { at: number; sources: SourceEntry[] | null } | null = null;

async function readSources(fetchImpl: typeof fetch): Promise<SourceEntry[] | null> {
  if (sourcesCache && Date.now() - sourcesCache.at < PAGE_TTL_MS) return sourcesCache.sources;
  let sources: SourceEntry[] | null;
  try {
    sources = await serverApi(fetchImpl).listSources();
  } catch {
    sources = null;
  }
  sourcesCache = { at: Date.now(), sources };
  return sources;
}

export const load: PageServerLoad = async ({ params, fetch, setHeaders }) => {
  const ats = atsPage(params.source);
  if (!ats) error(404, 'Not found');

  // Let the CDN and the browser hold it for the same window the server does.
  setHeaders({ 'cache-control': 'public, max-age=60' });

  const sources = await readSources(fetch);
  const entry = sources?.find((s) => s.source === ats.source) ?? null;
  return { ats, figures: atsFigures(entry) };
};
