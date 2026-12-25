// Tracks which jobs the signed-in user has hidden (dismissed), so the browse list
// and search results can exclude them from the feed. The set of dismissed
// public_slugs is read once from GET /api/v1/me/tracking/dismissed (the browse
// view triggers the load); hiding a job updates the set at once so it drops out of
// the feed, and undo puts it back — both without a reload. Every surface that hides
// a job or takes that back goes through hideJob and unhideJob.
//
// Sibling of savedJobs.svelte.ts: same two-way toggle shape, different mark. A
// dismissed slug means "keep this out of my feed".
//
// SSR-safe and auth-agnostic (see UserResource): the load is a browser-only no-op
// and the set stays empty for signed-out users. A failed load leaves the set empty —
// nothing is excluded, the correct degraded state.

import { api } from '#lib/api.js';
import type { UserJob } from '#lib/types.js';
import { SlugSet } from '#lib/userResource.svelte.js';

class DismissedJobs extends SlugSet {
  protected list(): Promise<string[]> {
    return api.listDismissedSlugs();
  }
}

const dismissedJobs = new DismissedJobs();

export function isDismissed(slug: string): boolean {
  return dismissedJobs.has(slug);
}

/** Hide a job: here at once, then on the server. When the server refuses, the job is back as it
 *  was and the promise rejects. */
export function hideJob(slug: string): Promise<void> {
  return dismissedJobs.write(slug, true, () => api.dismissJob(slug));
}

/** Take a hide back, the same way. */
export function unhideJob(slug: string): Promise<void> {
  return dismissedJobs.write(slug, false, () => api.undismissJob(slug));
}

/** Take a job's mark from the record a view of its page answers with. Needs no list, so that
 *  page does not load them all. */
export function readDismissed(slug: string, record: Promise<UserJob>): Promise<void> {
  return dismissedJobs.read(
    slug,
    record.then((it) => it.dismissed_at != null),
  );
}

export function ensureDismissedLoaded(): Promise<void> {
  return dismissedJobs.ensureLoaded();
}
