import { beforeEach, describe, expect, it, vi } from 'vitest';

// The store only runs its load in a browser; the components project's stub says otherwise.
vi.mock('$app/env', () => ({ browser: true }));

const { listDismissedSlugs, undismissJob } = vi.hoisted(() => ({ listDismissedSlugs: vi.fn(), undismissJob: vi.fn() }));
vi.mock('#lib/api.js', () => ({ api: { listDismissedSlugs, undismissJob } }));

import type { UserJob } from '#lib/types.js';
import { resetUserStores } from '#lib/userResource.svelte.js';
import {
  ensureDismissedLoaded,
  followDismissed,
  isDismissed,
  markDismissed,
  markUndismissed,
} from './dismissedJobs.svelte';
import { HiddenJobUndo } from './components/hiddenJobUndo.svelte';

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

describe('the answer about one job', () => {
  const hiddenRecord = { dismissed_at: '2026-12-25T12:00:00Z' } as UserJob;
  const plainRecord = { dismissed_at: null } as UserJob;

  it('gives way to an unhide made in Activity meanwhile', async () => {
    const hide = Promise.withResolvers<UserJob>();
    const following = followDismissed('acme-job', hide.promise);
    markUndismissed('acme-job');
    hide.resolve(hiddenRecord);
    await following;
    expect(isDismissed('acme-job')).toBe(false);
  });

  it('is dropped when the reader has signed out meanwhile', async () => {
    const hide = Promise.withResolvers<UserJob>();
    const following = followDismissed('acme-job', hide.promise);
    resetUserStores();
    hide.resolve(hiddenRecord);
    await following;
    expect(isDismissed('acme-job')).toBe(false);
  });

  // The view of the job's page, recorded before the write that was sent first.
  it('wins over a view that missed the hide of a card', async () => {
    const hide = Promise.withResolvers<UserJob>();
    markDismissed('acme-job');
    const following = followDismissed('acme-job', hide.promise);
    await followDismissed('acme-job', Promise.resolve(plainRecord), 'read');
    hide.resolve(hiddenRecord);
    await following;
    expect(isDismissed('acme-job')).toBe(true);
  });

  it('wins over a view that missed the undo of the toast', async () => {
    const reply = Promise.withResolvers<UserJob>();
    undismissJob.mockReturnValue(reply.promise);
    const toast = new HiddenJobUndo();
    toast.onHide('acme-job');
    const undoing = toast.undo();
    await followDismissed('acme-job', Promise.resolve(hiddenRecord), 'read');
    reply.resolve(plainRecord);
    await undoing;
    expect(isDismissed('acme-job')).toBe(false);
  });

  it('restores the mark of a card when the list was read before the hide was recorded', async () => {
    const hide = Promise.withResolvers<UserJob>();
    markDismissed('acme-job');
    const following = followDismissed('acme-job', hide.promise);
    listDismissedSlugs.mockResolvedValue([]);
    await ensureDismissedLoaded();
    expect(isDismissed('acme-job')).toBe(false);
    hide.resolve(hiddenRecord);
    await following;
    expect(isDismissed('acme-job')).toBe(true);
  });

  it('outlives a list that was asked for before it', async () => {
    const list = Promise.withResolvers<string[]>();
    listDismissedSlugs.mockReturnValue(list.promise);
    const loading = ensureDismissedLoaded();
    await followDismissed('acme-job', Promise.resolve(hiddenRecord));
    list.resolve([]);
    await loading;
    expect(isDismissed('acme-job')).toBe(true);
  });
});
