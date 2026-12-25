import { beforeEach, expect, it, vi } from 'vitest';

// The store only runs its load in a browser; the components project's stub says otherwise.
vi.mock('$app/env', () => ({ browser: true }));

const { listDismissedSlugs } = vi.hoisted(() => ({ listDismissedSlugs: vi.fn() }));
vi.mock('#lib/api.js', () => ({ api: { listDismissedSlugs } }));

import { resetUserStores } from '#lib/userResource.svelte.js';
import { ensureDismissedLoaded, isDismissed, markDismissed, markUndismissed } from './dismissedJobs.svelte';

beforeEach(() => {
  resetUserStores();
  listDismissedSlugs.mockReset();
});

it('keeps a hide and an undo made while the list was on its way', async () => {
  const list = Promise.withResolvers<string[]>();
  listDismissedSlugs.mockReturnValue(list.promise);
  const loading = ensureDismissedLoaded();
  markDismissed('hidden-now');
  markUndismissed('taken-back');
  list.resolve(['taken-back', 'hidden-before']);
  await loading;

  expect(isDismissed('hidden-now')).toBe(true);
  expect(isDismissed('taken-back')).toBe(false);
  expect(isDismissed('hidden-before')).toBe(true);
});
