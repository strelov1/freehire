import { error } from '@sveltejs/kit';
import { certificationFiltersFromParams, certificationFiltersToParams } from '#lib/certifications.js';
import { PAGE_SIZE, pageExists, pageOffset, pageWithinWindow, parsePage } from '#lib/pagination.js';
import { serverApi } from '#lib/server/api.js';
import { rethrowUpstream } from '#lib/server/upstream.js';
import type { PageServerLoad } from './$types';

// One server-rendered page of certifications for the URL's filters.
export const load: PageServerLoad = async ({ url, fetch }) => {
  const filters = certificationFiltersFromParams(url.searchParams);
  const pageNumber = parsePage(url.searchParams);
  if (!pageWithinWindow(pageNumber)) error(404, 'Page not found');

  let list;
  try {
    list = await serverApi(fetch).listCertifications(
      certificationFiltersToParams(filters),
      PAGE_SIZE,
      pageOffset(pageNumber),
    );
  } catch (e) {
    rethrowUpstream(e);
  }
  const total = list.meta.total ?? 0;
  if (!pageExists(pageNumber, total)) error(404, 'Page not found');

  return { certifications: list.data, issuers: list.issuers, total, filters, pageNumber };
};
