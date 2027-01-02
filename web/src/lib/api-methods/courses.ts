import type { Http } from '../api-core';
import { ApiError, toSlice } from '../api-core';
import type { Course, CourseSitemapEntry, Page, Slice } from '../api-types';

export function coursesApi({ request, requestData }: Http) {
  /** A page of open courses. `filters` carries the list URL's facets (built by
   *  `courseFiltersToParams`); the API ORs a repeated facet. */
  async function listCourses(filters: URLSearchParams, limit: number, offset: number): Promise<Slice<Course>> {
    const params = new URLSearchParams(filters);
    params.set('limit', String(limit));
    params.set('offset', String(offset));
    return toSlice(await request<Page<Course>>(`/api/v1/courses?${params}`), offset);
  }

  /** One course, also once closed (`closed_at` set). 404 when unknown — and for the slug
   *  `sitemap`, which the API reads as its static sibling and answers with a list. */
  async function getCourse(slug: string): Promise<Course> {
    const data = await requestData<Course>(`/api/v1/courses/${encodeURIComponent(slug)}`);
    if (!data || typeof data !== 'object' || Array.isArray(data) || !('slug' in data)) {
      throw new ApiError(404, `not a course: /courses/${slug}`);
    }
    return data;
  }

  /** One sitemap file's worth of open course pages, from `offset`. */
  async function courseSitemap(offset: number): Promise<CourseSitemapEntry[]> {
    return requestData<CourseSitemapEntry[]>(`/api/v1/courses/sitemap?offset=${offset}`);
  }

  return { listCourses, getCourse, courseSitemap };
}
