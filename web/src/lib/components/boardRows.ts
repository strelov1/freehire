import { api, ApiError } from '#lib/api.js';
import type { MyJob } from '#lib/types.js';
import { trackingItem } from '#lib/trackingItem.js';

// The rows the board draws. The open application rides along even when the listing no longer
// serves it (a posting taken down), so the drawer is not closed under the reader's hands.
export async function fetchBoardRows(open?: { id: string; job?: { public_slug: string } | null }): Promise<MyJob[]> {
  const slice = await api.listMyJobs('board', 500, 0, { compact: true });
  const rows = slice.items;
  if (!open?.job || rows.some((row) => row.id === open.id)) return rows;
  try {
    const application = await api.getTrackedApplication(open.job.public_slug);
    return [...rows, trackingItem(open.id, application)];
  } catch (e) {
    if (e instanceof ApiError && e.status === 404) return rows;
    throw e;
  }
}
