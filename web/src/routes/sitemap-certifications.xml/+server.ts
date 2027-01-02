import { serverApi } from '#lib/server/api.js';
import { certificationSitemapPaths, retryableSitemap, urlsetXml, xmlResponse } from '#lib/sitemap.js';
import type { RequestHandler } from './$types';

// Every listed certification's page (/certifications itself is in the static-pages
// sitemap). One file: a few hundred pages, listed in one read.
export const GET: RequestHandler = ({ url, fetch }) =>
  retryableSitemap(async () => {
    const certifications = await serverApi(fetch).certificationSitemap();
    const entries = certificationSitemapPaths(certifications.map((c) => c.slug));
    return xmlResponse(urlsetXml(entries.map(({ path }) => ({ loc: `${url.origin}${path}` }))));
  });
