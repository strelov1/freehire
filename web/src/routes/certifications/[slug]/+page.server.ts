import { error } from '@sveltejs/kit';
import { ApiError } from '#lib/api.js';
import { serverApi } from '#lib/server/api.js';
import { rethrowUpstream } from '#lib/server/upstream.js';
import type { PageServerLoad } from './$types';

// A few courses, beside a link to the full list.
const COURSES_SHOWN = 4;

// An unknown slug is the site's 404; a withdrawn certification still renders, with its
// notice and noindex. The courses are an extra: without them the page still stands.
export const load: PageServerLoad = async ({ params, fetch }) => {
  const api = serverApi(fetch);
  const courses = api
    .listCourses(new URLSearchParams({ certification: params.slug }), COURSES_SHOWN, 0)
    .then(({ items, total }) => ({ items, total: total ?? items.length }))
    .catch(() => null);
  try {
    return { certification: await api.getCertification(params.slug), courses: await courses };
  } catch (e) {
    if (e instanceof ApiError && e.status === 404) error(404, 'Certification not found');
    rethrowUpstream(e);
  }
};
