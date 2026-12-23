import { describe, it, expect } from 'vitest';
import { notificationTarget } from './notificationTarget';

describe('notificationTarget', () => {
  it('sends a reminder to its job', () => {
    expect(notificationTarget({ kind: 'reminder', public_slug: 'acme-go-engineer' })).toEqual({
      kind: 'job',
      slug: 'acme-go-engineer',
    });
  });

  it('sends a job-closed nudge to its job', () => {
    expect(notificationTarget({ kind: 'nudge_job_closed', public_slug: 'acme-go-engineer' })).toEqual({
      kind: 'job',
      slug: 'acme-go-engineer',
    });
  });

  it('sends a single-job subscription digest to its job', () => {
    expect(notificationTarget({ kind: 'subscription_digest', public_slug: 'acme-go-engineer' })).toEqual({
      kind: 'job',
      slug: 'acme-go-engineer',
    });
  });

  it('sends a multi-job digest to its own jobs-list page', () => {
    expect(
      notificationTarget({
        id: 42,
        kind: 'subscription_digest',
        public_slug: null,
        jobs: [{ title: 'A', company: 'Acme', slug: 'a' }],
      }),
    ).toEqual({ kind: 'digest', id: 42 });
  });

  it('sends a digest with neither a slug nor a jobs snapshot nowhere (defensive)', () => {
    expect(notificationTarget({ id: 42, kind: 'subscription_digest', public_slug: null })).toEqual({
      kind: 'none',
    });
  });

  it('sends a follow-up nudge to the tracking board, not the job', () => {
    expect(notificationTarget({ kind: 'nudge_follow_up', public_slug: 'acme-go-engineer' })).toEqual({
      kind: 'tracking',
    });
  });

  it('opens the application drawer from an interview-prep notification', () => {
    expect(notificationTarget({ kind: 'nudge_interview_prep', public_slug: 'acme-go-engineer' })).toEqual({
      kind: 'tracking',
      slug: 'acme-go-engineer',
    });
  });

  // The three auto-apply outcome kinds now deep-link to the specific application's
  // drawer, like auto_apply_ready_for_review already does.
  it('sends a nudge_auto_apply_submitted nudge to the specific application', () => {
    expect(notificationTarget({ kind: 'nudge_auto_apply_submitted', public_slug: 'acme-go-engineer' })).toEqual({
      kind: 'tracking',
      slug: 'acme-go-engineer',
    });
  });

  it.each(['nudge_auto_apply_blocked', 'nudge_auto_apply_failed'] as const)(
    'sends a %s nudge to the application chat',
    (kind) => {
      expect(notificationTarget({ kind, public_slug: 'acme-go-engineer' })).toEqual({
        kind: 'tracking',
        slug: 'acme-go-engineer',
        chat: true,
      });
    },
  );

  // A nudge always carries a slug in practice, but the function is slug-first: no
  // slug means nothing to open, even for a kind that would otherwise route to the
  // tracking board.
  it('sends nowhere when a nudge kind somehow has no slug', () => {
    expect(notificationTarget({ kind: 'nudge_follow_up', public_slug: null })).toEqual({ kind: 'none' });
  });

  it('sends a tailored-CV-ready notification to the tailoring workspace, not the job page', () => {
    expect(notificationTarget({ kind: 'auto_apply_tailor_ready', public_slug: 'acme-go-engineer' })).toEqual({
      kind: 'tailor',
      slug: 'acme-go-engineer',
    });
  });

  it('sends an auto-apply ready-for-review notification to the tracking board, deep-linked to the job', () => {
    expect(notificationTarget({ kind: 'auto_apply_ready_for_review', public_slug: 'acme-go-engineer' })).toEqual({
      kind: 'tracking',
      slug: 'acme-go-engineer',
    });
  });

  // A mock notice carries no slug: it opens the member's own mock interviews, the page its
  // email links to as well.
  it('sends every buddy mock notice to the mock interviews page', () => {
    for (const kind of ['buddy_mock_booked', 'buddy_mock_cancelled', 'buddy_mock_reminder'] as const) {
      expect(notificationTarget({ kind, public_slug: null })).toEqual({ kind: 'mocks' });
    }
  });

  it('sends a recruiter cancellation to the interviews page', () => {
    expect(notificationTarget({ kind: 'booking_link_cancelled', public_slug: null })).toEqual({ kind: 'interviews' });
  });

  // A reaction opens the feed it was given in; a buddy message or invitation opens the chats.
  it('sends a buddy reaction to the feed and a buddy message to the chats', () => {
    expect(notificationTarget({ kind: 'buddy_reaction', public_slug: null })).toEqual({ kind: 'buddies' });
    for (const kind of ['buddy_message', 'buddy_invitation'] as const) {
      expect(notificationTarget({ kind, public_slug: null })).toEqual({ kind: 'buddy_chats' });
    }
  });
});
