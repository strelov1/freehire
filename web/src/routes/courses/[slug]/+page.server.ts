import { error } from '@sveltejs/kit';
import { ApiError } from '#lib/api.js';
import { serverApi } from '#lib/server/api.js';
import { rethrowUpstream } from '#lib/server/upstream.js';
import type { PageServerLoad } from './$types';

// One course, server-rendered. A closed one still renders, with its notice and noindex:
// links to it outlive it.
export const load: PageServerLoad = async ({ params, fetch }) => {
  try {
    return { course: await serverApi(fetch).getCourse(params.slug) };
  } catch (e) {
    if (e instanceof ApiError && e.status === 404) error(404, 'Course not found');
    rethrowUpstream(e);
  }
};
