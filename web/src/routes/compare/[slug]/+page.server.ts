import { error } from '@sveltejs/kit';
import { rivalBySlug } from '#lib/compare.js';
import { loadOurFacts } from '#lib/server/compareFacts.js';
import type { PageServerLoad } from './$types';

// One page per compared product. The product's facts are static and dated (#lib/compare);
// only freehire's own price, allowance and catalogue size are read live, on the server, so
// the comparison a crawler indexes carries them.
export const load: PageServerLoad = async ({ params, fetch }) => {
  const rival = rivalBySlug(params.slug);
  if (!rival) error(404, 'Not found');
  return { slug: rival.slug, ours: await loadOurFacts(fetch) };
};
