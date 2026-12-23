import { beforeEach, describe, expect, it, vi } from 'vitest';

import type { JobCard } from '#lib/types.js';

const { askConfirmTailor, goto } = vi.hoisted(() => ({ askConfirmTailor: vi.fn(), goto: vi.fn() }));
vi.mock('#lib/confirmTailorDialog.svelte.js', () => ({ askConfirmTailor }));
vi.mock('$app/navigation', () => ({ goto }));

import { jobTailorStart } from './jobTailorStart.svelte';

const job: JobCard = { public_slug: 'acme-eng', title: 'Engineer', company: 'Acme' } as JobCard;

// `busy` is read through a getter: a destructured or snapshotted false would leave the
// drawer's button enabled for a second press and never saying it is preparing.
describe('jobTailorStart', () => {
  beforeEach(() => vi.clearAllMocks());

  it('exposes busy reactively while the confirm dialog is open', async () => {
    let answer!: (choice: { baseCvId: string } | null) => void;
    askConfirmTailor.mockReturnValue(new Promise((r) => (answer = r)));
    const tailor = jobTailorStart(() => job);
    expect(tailor.busy).toBe(false);

    const running = tailor.start();
    expect(tailor.busy).toBe(true);
    answer({ baseCvId: 'cv-1' });
    await running;
    // tailorHref resolves the route in the browser; here the pattern stands in for it.
    expect(goto).toHaveBeenCalledWith('/tailor/[slug]?base=cv-1');
  });

  it('releases busy when the dialog is dismissed, and does nothing without a posting', async () => {
    askConfirmTailor.mockResolvedValue(null);
    const tailor = jobTailorStart(() => job);
    await tailor.start();
    expect(tailor.busy).toBe(false);
    expect(goto).not.toHaveBeenCalled();

    await jobTailorStart(() => null).start();
    expect(askConfirmTailor).toHaveBeenCalledTimes(1);
  });
});
