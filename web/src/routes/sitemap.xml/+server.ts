import { landingCategories } from '#lib/roleLandings.js';
import { serverApi } from '#lib/server/api.js';
import {
  JOB_SITEMAP_CHUNK,
  SITEMAP_CHUNK,
  courseSitemapOffsets,
  sitemapIndexLocs,
  sitemapIndexXml,
  xmlResponse,
  retryableSitemap,
} from '#lib/sitemap.js';
import type { RequestHandler } from './$types';

// The sitemap index: the static pages, the freshest-first job sub-sitemaps, one paged
// job sub-sitemap per index page, and one company sub-sitemap per index page. Both
// cursor lists are offsets the backend derives from a document count the search engine
// reports for free, so building the index costs no catalogue read at all. Cached; a
// sub-sitemap is fetched only when a crawler follows its URL.
//
// What goes in the list, and in what order, lives in sitemapIndexLocs — the order is a
// requirement, and a requirement asserted against a rendered XML string is barely
// asserted at all.
export const GET: RequestHandler = ({ url, fetch }) =>
  retryableSitemap(async () => {
    const api = serverApi(fetch);
    // Independent reads; run them together rather than in series.
    const [companyOffsets, jobOffsets, courseTotal] = await Promise.all([
      api.sitemapCompanyBoundaries(SITEMAP_CHUNK),
      api.sitemapJobBoundaries(JOB_SITEMAP_CHUNK),
      // The courses are a side section: their failure leaves out their files, not the site's.
      api
        .listCourses(new URLSearchParams(), 1, 0)
        .then((courses) => courses.total ?? 0)
        .catch(() => 0),
    ]);

    return xmlResponse(
      sitemapIndexXml(
        sitemapIndexLocs({
          origin: url.origin,
          roleCategorySlugs: landingCategories().map(({ slug }) => slug),
          jobOffsets,
          companyOffsets,
          courseOffsets: courseSitemapOffsets(courseTotal),
        }),
      ),
    );
  });
