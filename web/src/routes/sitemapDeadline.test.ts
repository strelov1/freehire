import { describe, expect, it, vi } from 'vitest';
import { ApiError } from '#lib/api.js';

// Every API read a sitemap route makes, each one past its deadline.
const deadline = () => Promise.reject(new ApiError(504, 'The API did not answer within 10000ms'));
vi.mock('#lib/server/api.js', () => ({ serverApi: () => new Proxy({}, { get: () => deadline }) }));
vi.mock('#lib/server/insights.js', () => ({ loadInsightsGate: () => deadline() }));

const routes = {
  '/sitemap.xml': await import('./sitemap.xml/+server.js'),
  '/sitemap-certifications.xml': await import('./sitemap-certifications.xml/+server.js'),
  '/sitemap-companies.xml': await import('./sitemap-companies.xml/+server.js'),
  '/sitemap-events.xml': await import('./sitemap-events.xml/+server.js'),
  '/sitemap-courses.xml?offset=0': await import('./sitemap-courses.xml/+server.js'),
  '/sitemap-insights.xml': await import('./sitemap-insights.xml/+server.js'),
  '/sitemap-jobs.xml?offset=8600000': await import('./sitemap-jobs.xml/+server.js'),
  '/sitemap-jobs-fresh.xml': await import('./sitemap-jobs-fresh.xml/+server.js'),
  '/sitemap-roles.xml?category=backend': await import('./sitemap-roles.xml/+server.js'),
};

describe('a sitemap whose API read passes the SSR deadline', () => {
  it.each(Object.entries(routes))('%s asks the crawler to retry instead of answering 500', async (path, route) => {
    const event = { url: new URL(path, 'https://freehire.me'), fetch };
    // `never`: each route types its event by its own id, and no one type is all of them.
    const res = await route.GET(event as never);

    expect(res.status).toBe(503);
    expect(res.headers.get('retry-after')).toBe('10');
    expect(res.headers.get('cache-control')).toBe('no-store');
  });
});
