import { ourFacts, type OurFacts } from '#lib/compare.js';
import { serverApi } from './api.js';

const settledValue = <T>(r: PromiseSettledResult<T>): T | null => (r.status === 'fulfilled' ? r.value : null);

/** freehire's live price, auto-apply allowance and catalogue size for the comparison
 *  pages, read on the server so the figures are in the HTML a crawler sees.
 *
 *  `allSettled`, not `all`: a page comparing products must render without either call.
 *  A missing figure is worded around by `ourText`, never shown as a stale number. */
export async function loadOurFacts(fetch: typeof globalThis.fetch): Promise<OurFacts> {
  const api = serverApi(fetch);
  const [plans, scale] = await Promise.allSettled([api.plans(), api.catalogScale()]);
  return ourFacts(settledValue(plans), settledValue(scale));
}
