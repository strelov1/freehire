import { error } from '@sveltejs/kit';
import { ApiError } from '#lib/api.js';
import { serverApi } from '#lib/server/api.js';
import { rethrowUpstream } from '#lib/server/upstream.js';
import type { PageServerLoad } from './$types';

// An unknown slug is the site's 404; a withdrawn certification still renders, with its
// notice and noindex.
export const load: PageServerLoad = async ({ params, fetch }) => {
  try {
    return { certification: await serverApi(fetch).getCertification(params.slug) };
  } catch (e) {
    if (e instanceof ApiError && e.status === 404) error(404, 'Certification not found');
    rethrowUpstream(e);
  }
};
