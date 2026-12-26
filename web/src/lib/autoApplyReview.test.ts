import { describe, it, expect } from 'vitest';
import { autoApplyNeedsReviewBadge } from './autoApplyReview';

describe('autoApplyNeedsReviewBadge', () => {
  it('shows for pending_review, blocked and tailor_failed', () => {
    expect(autoApplyNeedsReviewBadge('pending_review')).toBe(true);
    expect(autoApplyNeedsReviewBadge('blocked')).toBe(true);
    // A run that never produced a CV stopped just as surely as a blocked one did, and the
    // candidate has no other way to notice: nothing on the card changes otherwise.
    expect(autoApplyNeedsReviewBadge('tailor_failed')).toBe(true);
  });

  it('hides for tailoring, approved, declined, failed, and no attempt', () => {
    for (const status of ['tailoring', 'approved', 'declined', 'failed', null, undefined]) {
      expect(autoApplyNeedsReviewBadge(status)).toBe(false);
    }
  });
});
