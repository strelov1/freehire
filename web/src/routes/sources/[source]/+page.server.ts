import { error } from '@sveltejs/kit';
import { atsFigures, atsPage } from '#lib/atsPages.js';
import { readSources } from '#lib/server/sources.js';
import type { PageServerLoad } from './$types';

// One page per applicant tracking system people search by hand (#lib/atsPages). The copy is
// fixed; the figures are the platform's entry in the same snapshot /sources renders, read on
// the server so the HTML a crawler sees carries them. Best-effort like /sources: a failed
// read renders the page without numbers rather than erroring it.
//
// The response sets no Cache-Control of its own. The root layout renders a signed-in
// visitor's header state into the page, and a route's own header would stop the
// cacheControl hook (hooks.server.ts, #lib/httpCache) from labelling that render private.
export const load: PageServerLoad = async ({ params, fetch }) => {
  const ats = atsPage(params.source);
  if (!ats) error(404, 'Not found');

  const sources = await readSources(fetch);
  const entry = sources?.find((s) => s.source === ats.source) ?? null;
  return { ats, figures: atsFigures(entry) };
};
