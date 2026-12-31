import { api } from '#lib/api.js';
import { refreshAppliedCompanies } from '#lib/appliedCompanies.svelte.js';
import type { BoardItem } from '#lib/board.js';

// The write behind "No stage", whether picked from a selector or by dropping a card
// into the inbox column.
export async function clearStage(item: BoardItem) {
  item.stage = null;
  item.applied_at = null;
  // Keeping the bookmark only means something while there is a posting to bookmark.
  // An application whose posting was removed has no saved mark to preserve, and
  // saveJob is addressed by a slug it does not have.
  if (item.job) {
    await api.saveJob(item.job.public_slug);
    item.saved_at ??= new Date().toISOString();
  }
  await api.clearApplicationStage(item.id);
  void refreshAppliedCompanies();
}
