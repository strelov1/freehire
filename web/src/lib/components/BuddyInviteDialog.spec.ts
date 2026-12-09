import { fireEvent, render, screen } from '@testing-library/svelte';
import { expect, it, vi } from 'vitest';
import { BEFORE_EDGE_RELOAD } from '#lib/edgeChallenge.js';
import BuddyInviteDialog from './BuddyInviteDialog.svelte';

it('prevents automatic edge recovery while a first-message draft is open', async () => {
  const dialog = render(BuddyInviteDialog, { open: true, handle: 'buddy', onsent: vi.fn() });
  const reloadAllowed = () => window.dispatchEvent(new Event(BEFORE_EDGE_RELOAD, { cancelable: true }));

  expect(reloadAllowed()).toBe(true);
  await fireEvent.input(await screen.findByRole('textbox', { name: 'Message' }), {
    target: { value: 'Hello there' },
  });
  expect(reloadAllowed()).toBe(false);

  await dialog.rerender({ open: false });
  expect(reloadAllowed()).toBe(true);
});
