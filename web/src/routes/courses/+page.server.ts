import { error } from '@sveltejs/kit';
import { courseFiltersFromParams, courseFiltersToParams } from '#lib/courses.js';
import { PAGE_SIZE, pageExists, pageOffset, pageWithinWindow, parsePage } from '#lib/pagination.js';
import { serverApi } from '#lib/server/api.js';
import { certificationNames } from '#lib/server/certificationNames.js';
import { rethrowUpstream } from '#lib/server/upstream.js';
import type { PageServerLoad } from './$types';

// One server-rendered page of courses for the URL's filters. Page refusals mirror the
// events list: past the window before searching, past the last filled page after.
export const load: PageServerLoad = async ({ url, fetch }) => {
  const filters = courseFiltersFromParams(url.searchParams);
  const pageNumber = parsePage(url.searchParams);
  if (!pageWithinWindow(pageNumber)) error(404, 'Page not found');

  const api = serverApi(fetch);
  let slice;
  try {
    slice = await api.listCourses(courseFiltersToParams(filters), PAGE_SIZE, pageOffset(pageNumber));
  } catch (e) {
    rethrowUpstream(e);
  }
  if (!pageExists(pageNumber, slice.total)) error(404, 'Page not found');

  return {
    courses: slice.items,
    total: slice.total ?? 0,
    filters,
    pageNumber,
    certificationNames: await certificationNames(api, filters.certification),
  };
};
