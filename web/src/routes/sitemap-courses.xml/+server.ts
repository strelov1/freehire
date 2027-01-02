import { serverApi } from '#lib/server/api.js';
import { courseSitemapPaths, retryableSitemap, urlsetXml, xmlResponse } from '#lib/sitemap.js';
import type { RequestHandler } from './$types';

// One chunk of open course pages (/courses itself is in the static-pages sitemap). Closed
// courses are not here: their pages still answer, but noindex.
export const GET: RequestHandler = ({ url, fetch }) =>
  retryableSitemap(async () => {
    const offset = Math.max(0, Math.trunc(Number(url.searchParams.get('offset'))) || 0);
    const courses = await serverApi(fetch).courseSitemap(offset);
    return xmlResponse(
      urlsetXml(courseSitemapPaths(courses).map(({ path, lastmod }) => ({ loc: `${url.origin}${path}`, lastmod }))),
    );
  });
