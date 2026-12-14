import { error } from '@sveltejs/kit';
import { ApiError } from '#lib/api.js';
import { serverApi } from '#lib/server/api.js';
import { rethrowUpstream } from '#lib/server/upstream.js';
import type { PageServerLoad } from './$types';

// One event, server-rendered. An unknown slug is the site's 404, the way an unknown
// company is; a closed event still renders (with its ended notice and noindex), since
// links to it outlive it.
export const load: PageServerLoad = async ({ params, fetch }) => {
  try {
    return { event: await serverApi(fetch).getEvent(params.slug) };
  } catch (e) {
    if (e instanceof ApiError && e.status === 404) error(404, 'Event not found');
    rethrowUpstream(e);
  }
};
