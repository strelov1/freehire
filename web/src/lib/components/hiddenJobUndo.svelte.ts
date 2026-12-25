import { unhideJob } from '#lib/dismissedJobs.svelte.js';

/**
 * The pending "Job hidden — Undo" toast, or null. Set when a card is hidden; the toast owns
 * its auto-dismiss. Undo brings the card back to the feed; when the server refuses, it leaves
 * again, and the durable recovery path is Activity → Hidden.
 */
export class HiddenJobUndo {
  pending = $state<{ slug: string } | null>(null);

  onHide = (slug: string) => {
    this.pending = { slug };
  };

  close = () => {
    this.pending = null;
  };

  undo = async () => {
    const pending = this.pending;
    if (!pending) return;
    this.pending = null;
    await unhideJob(pending.slug).catch(() => {});
  };
}
