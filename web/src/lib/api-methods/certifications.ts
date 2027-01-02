import type { Http } from '../api-core';
import { ApiError } from '../api-core';
import type { Certification, CertificationList, CertificationSitemapEntry } from '../api-types';

export function certificationsApi({ request, requestData }: Http) {
  /** A page of certifications. `filters` carries the list URL's facets (built by
   *  `certificationFiltersToParams`). */
  async function listCertifications(
    filters: URLSearchParams,
    limit: number,
    offset: number,
  ): Promise<CertificationList> {
    const params = new URLSearchParams(filters);
    params.set('limit', String(limit));
    params.set('offset', String(offset));
    return request<CertificationList>(`/api/v1/certifications?${params}`);
  }

  /** One certification, also once withdrawn (`closed_at` set). 404 when unknown.
   *
   *  The shape check is getEvent's: `/certifications/sitemap` is a static sibling of the
   *  slug route and answers 200 with a list. */
  async function getCertification(slug: string): Promise<Certification> {
    const data = await requestData<Certification>(`/api/v1/certifications/${encodeURIComponent(slug)}`);
    if (!data || typeof data !== 'object' || Array.isArray(data) || !('slug' in data)) {
      throw new ApiError(404, `not a certification: /certifications/${slug}`);
    }
    return data;
  }

  async function certificationSitemap(): Promise<CertificationSitemapEntry[]> {
    return requestData<CertificationSitemapEntry[]>('/api/v1/certifications/sitemap');
  }

  return { listCertifications, getCertification, certificationSitemap };
}
