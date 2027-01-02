import { error } from '@sveltejs/kit';
import { ApiError } from '#lib/api.js';
import { serverApi } from '#lib/server/api.js';
import { certificationNames } from '#lib/server/certificationNames.js';
import { rethrowUpstream } from '#lib/server/upstream.js';
import type { PageServerLoad } from './$types';

// One course, server-rendered. A closed one still renders, with its notice and noindex:
// links to it outlive it.
export const load: PageServerLoad = async ({ params, fetch }) => {
  const api = serverApi(fetch);
  try {
    const course = await api.getCourse(params.slug);
    return { course, certificationNames: await certificationNames(api, course.certifications) };
  } catch (e) {
    if (e instanceof ApiError && e.status === 404) error(404, 'Course not found');
    rethrowUpstream(e);
  }
};
