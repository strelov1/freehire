import type { Http } from '../api-core';
import { jsonBody } from '../api-core';
import type { components } from '#lib/generated/api.js';

type Schemas = components['schemas'];
export type JobRemovalCheckout = Schemas['JobRemovalCheckout'];

export function jobRemovalApi({ requestData }: Http) {
  return {
    /** Starts the Stripe Checkout of a paid removal; the caller sends the browser to the returned url. */
    createJobRemoval: (job: string) =>
      requestData<JobRemovalCheckout>(
        '/api/v1/job-removals',
        jsonBody('POST', { job } satisfies Schemas['JobRemovalRequest']),
      ),
  };
}
