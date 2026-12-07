import { fireEvent, render, screen } from '@testing-library/svelte';
import { expect, it, vi } from 'vitest';
import { BEFORE_EDGE_RELOAD } from '#lib/edgeChallenge.js';
import RequestReferralModal from './RequestReferralModal.svelte';

const { fetchMock } = vi.hoisted(() => ({ fetchMock: vi.fn<typeof fetch>() }));

vi.mock('#lib/api.js', async (importOriginal) => {
  const original = await importOriginal<typeof import('#lib/api.js')>();
  return { ...original, api: original.createApi(fetchMock) };
});

it('keeps the referral draft when the edge challenges a submission', async () => {
  fetchMock
    .mockResolvedValueOnce(Response.json({ data: { tailored: [], has_resume: true } }))
    .mockResolvedValueOnce(new Response('challenge', { status: 403, headers: { 'cf-mitigated': 'challenge' } }));
  const dialog = render(RequestReferralModal, { companySlug: 'example', companyName: 'Example', onClose: vi.fn() });
  const canReload = () => window.dispatchEvent(new Event(BEFORE_EDGE_RELOAD, { cancelable: true }));
  expect(canReload()).toBe(true);
  await fireEvent.click(await screen.findByRole('button', { name: 'Use my uploaded CV' }));
  await fireEvent.input(screen.getByRole('textbox', { name: 'Your LinkedIn profile' }), {
    target: { value: 'https://linkedin.com/in/example' },
  });
  await fireEvent.input(screen.getByRole('textbox', { name: 'Email' }), { target: { value: 'person@example.test' } });
  await fireEvent.input(screen.getByRole('textbox', { name: /note/i }), { target: { value: 'My introduction' } });

  const challengeEvents: Event[] = [];
  window.addEventListener(BEFORE_EDGE_RELOAD, (event) => challengeEvents.push(event), { once: true });
  await fireEvent.click(screen.getByRole('button', { name: 'Send request' }));

  expect(await screen.findByText('Something went wrong. Please try again.')).toBeTruthy();
  expect(challengeEvents.map((event) => event.defaultPrevented)).toEqual([true]);
  expect(screen.getByDisplayValue('person@example.test')).toBeTruthy();
  expect(screen.getByDisplayValue('My introduction')).toBeTruthy();
  dialog.unmount();
  expect(canReload()).toBe(true);
});
