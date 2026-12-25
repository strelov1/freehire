// Tracks which jobs the signed-in user has hidden (dismissed), so the browse list
// and search results can exclude them from the feed. The set of dismissed
// public_slugs is read once from GET /api/v1/me/tracking/dismissed (the browse
// view triggers the load); hiding a job from a card updates the set locally so it
// drops out of the feed immediately, and undo puts it back — both without a reload.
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

export function markDismissed(slug: string) {
  dismissedJobs.mark(slug);
}

export function markUndismissed(slug: string) {
  dismissedJobs.unmark(slug);
}

/** Take a job's mark from the record the server answers a hide or an undo with, or a view
 *  (`read`). Needs no list, so a page about one job does not load them all. */
export function followDismissed(slug: string, record: Promise<UserJob>, to: 'read' | 'write' = 'write'): Promise<void> {
  return dismissedJobs.follow(
    slug,
    record.then((it) => it.dismissed_at != null),
    to,
  );
}

export function ensureDismissedLoaded(): Promise<void> {
  return dismissedJobs.ensureLoaded();
}
