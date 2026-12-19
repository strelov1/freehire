import type { Collection } from './generated/contracts';
import type { Job } from './types';

// The company collection of talent networks (TalentNetworks in internal/job/collections):
// companies where people apply to join a pool and are matched to client work. Their
// postings stay listed, but the job page says where they come from and, like the
// collection's landing, is kept out of search results (jobPageRobots, collectionPageRobots).
// `satisfies` holds the slug to the generated registry; the import is type-only, so the
// registry stays out of the job page's bundle.
export const TALENT_NETWORKS = 'talent-networks' satisfies Collection['slug'];

/** Whether the posting's company is in the talent-networks collection. */
export function isTalentNetworkJob(job: Pick<Job, 'collections'>): boolean {
  return job.collections.includes(TALENT_NETWORKS);
}
