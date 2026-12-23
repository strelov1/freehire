// Where tapping a notification card navigates — the pure decision behind design.md's
// decision 5 (openspec/changes/add-notification-center), kept out of the component so
// it can be tested without mounting Svelte.

import type { NotificationItem } from './types';

export type NotificationTarget =
  | { kind: 'job'; slug: string }
  | { kind: 'tracking'; slug?: string; chat?: boolean }
  | { kind: 'digest'; id: number }
  | { kind: 'tailor'; slug: string }
  | { kind: 'mocks' }
  | { kind: 'interviews' }
  | { kind: 'buddies' }
  | { kind: 'buddy_chats' }
  | { kind: 'none' };

/** A card with no `public_slug` and no `jobs` snapshot has nothing to open.
 *  `nudge_follow_up` points at the tracking board. `nudge_interview_prep` opens
 *  the application drawer, where the candidate can start a rehearsal. The three auto-apply outcome
 *  kinds (`nudge_auto_apply_submitted`/`blocked`/`failed`) used to follow that
 *  same rule, but now deep-link to the specific application instead, like
 *  `auto_apply_ready_for_review` below — internal/engage/nudge's
 *  transports.go now builds a per-application link for these three kinds too,
 *  and the drawer has a status banner for every live auto-apply state, so there
 *  is always something worth jumping straight to. `auto_apply_tailor_ready` points
 *  at the tailoring workspace, not the job page — `/tailor/[slug]` idempotently
 *  resolves the same tailored CV a fresh tailoring bootstrap would (see
 *  openspec/changes/auto-apply-tailored-resume), so no CV id needs to travel with
 *  the notification. Historical rows only: auto-apply-review-tracking moved this
 *  notification to fire later, as `auto_apply_ready_for_review`, which points at the
 *  tracking board deep-linked to the job's own drawer (`tracking.slug`) — the
 *  tailoring workspace has no approve/decline affordance and was never meant to be
 *  one. Every other slug-bearing kind (reminder, nudge_job_closed, a single-job
 *  subscription_digest) points at the job. A multi-job subscription digest carries
 *  no slug but does carry `jobs` — it points at its own jobs-list page instead. */
export function notificationTarget(
  item: Pick<NotificationItem, 'kind' | 'public_slug'> & Partial<Pick<NotificationItem, 'id' | 'jobs'>>,
): NotificationTarget {
  if (item.public_slug) {
    if (item.kind === 'nudge_follow_up') {
      return { kind: 'tracking' };
    }
    // A stopped attempt opens the drawer's chat, where its open questions are answered.
    if (item.kind === 'nudge_auto_apply_blocked' || item.kind === 'nudge_auto_apply_failed') {
      return { kind: 'tracking', slug: item.public_slug, chat: true };
    }
    if (item.kind === 'nudge_interview_prep' || item.kind === 'nudge_auto_apply_submitted') {
      return { kind: 'tracking', slug: item.public_slug };
    }
    if (item.kind === 'auto_apply_tailor_ready') {
      return { kind: 'tailor', slug: item.public_slug };
    }
    if (item.kind === 'auto_apply_ready_for_review') {
      return { kind: 'tracking', slug: item.public_slug };
    }
    return { kind: 'job', slug: item.public_slug };
  }
  // A buddy mock notice carries no slug; it opens the member's own mock interviews, which
  // is where its email links too.
  if (
    item.kind === 'buddy_mock_booked' ||
    item.kind === 'buddy_mock_cancelled' ||
    item.kind === 'buddy_mock_reminder'
  ) {
    return { kind: 'mocks' };
  }
  // A recruiter cancelling a booking-link meeting opens the candidate's interviews, where
  // the meeting is listed as cancelled.
  if (item.kind === 'booking_link_cancelled') return { kind: 'interviews' };
  // A reaction opens the feed it was given in; a message or an invitation, the chats.
  if (item.kind === 'buddy_reaction') return { kind: 'buddies' };
  if (item.kind === 'buddy_message' || item.kind === 'buddy_invitation') return { kind: 'buddy_chats' };
  if (item.kind === 'subscription_digest' && item.jobs && item.jobs.length > 0 && item.id != null) {
    return { kind: 'digest', id: item.id };
  }
  return { kind: 'none' };
}
