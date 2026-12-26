// Maps auto-apply's seven-value status (jobtracking/AssembleReviewInfo, openspec/changes/
// auto-apply-review-tracking) to the tracker's card badge — kept out of BoardCard.svelte so it
// unit-tests without mounting Svelte, mirroring autoApplyButton.ts's own convention.

/** Whether the board card shows its "needs your review" badge — an entry the candidate
 *  must act on (pending_review) or one that stopped and needs their attention (blocked,
 *  tailor_failed). `tailoring`, `approved` and terminal `declined`/`failed` entries show no
 *  badge: there is nothing new for the candidate to notice on the card itself.
 *
 *  `tailor_failed` earns one for the same reason `blocked` does — the attempt stopped and
 *  nothing else on the card says so. It is the state that used to be indistinguishable from
 *  `tailoring`, which is how three production entries sat for a day looking like work in
 *  progress. */
export function autoApplyNeedsReviewBadge(status?: string | null): boolean {
  return status === 'pending_review' || status === 'blocked' || status === 'tailor_failed';
}
