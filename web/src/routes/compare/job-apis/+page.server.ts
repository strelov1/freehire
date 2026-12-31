import { ourFacts } from '#lib/compare.js';
import { apiPrices } from '#lib/compare/jobApis.js';
import { serverApi } from '#lib/server/api.js';
import type { PageServerLoad } from './$types';

const settledValue = <T>(r: PromiseSettledResult<T>): T | null => (r.status === 'fulfilled' ? r.value : null);

// The other APIs are static and dated (#lib/compare/jobApis); freehire's own price and
// catalogue size are read live, and the page renders without either.
export const load: PageServerLoad = async ({ fetch }) => {
  const api = serverApi(fetch);
  const [plans, scale] = await Promise.allSettled([api.plans(), api.catalogScale()]);
  return {
    ours: ourFacts(settledValue(plans), settledValue(scale)),
    prices: apiPrices(settledValue(plans)),
  };
};
