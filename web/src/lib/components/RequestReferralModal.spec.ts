import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { beforeEach, expect, it, vi } from 'vitest';
import { BEFORE_EDGE_RELOAD } from '#lib/edgeChallenge.js';
import RequestReferralModal from './RequestReferralModal.svelte';

const { fetchMock } = vi.hoisted(() => ({ fetchMock: vi.fn<typeof fetch>() }));

vi.mock('#lib/api.js', async (importOriginal) => {
  const original = await importOriginal<typeof import('#lib/api.js')>();
  return { ...original, api: original.createApi(fetchMock) };
});

const canReload = () => window.dispatchEvent(new Event(BEFORE_EDGE_RELOAD, { cancelable: true }));

beforeEach(() => fetchMock.mockReset());

it('protects a pending file upload even with empty contact fields', async () => {
  const upload = Promise.withResolvers<Response>();
  fetchMock
    .mockResolvedValueOnce(Response.json({ data: { tailored: [], has_resume: false } }))
    .mockReturnValueOnce(upload.promise);
  render(RequestReferralModal, { companySlug: 'example', companyName: 'Example', onClose: vi.fn() });
  await screen.findByRole('button', { name: 'Upload my CV' });
  const file = new File(['PDF'], 'cv.pdf', { type: 'application/pdf' });
  const input = screen.getByLabelText(/upload my cv \(pdf/i);
  expect(canReload()).toBe(true);

  await fireEvent.change(input, { target: { files: [file] } });
  expect(canReload()).toBe(false);
  upload.resolve(Response.json({ error: 'Upload failed' }, { status: 422 }));
  await waitFor(() => expect(canReload()).toBe(true));
});

it('protects a changed CV attachment with empty contact fields', async () => {
  fetchMock.mockResolvedValueOnce(Response.json({ data: { tailored: [], has_resume: true } }));
  render(RequestReferralModal, { companySlug: 'example', companyName: 'Example', onClose: vi.fn() });
  const selectUploadedCV = await screen.findByRole('button', { name: 'Use my uploaded CV' });
  expect(canReload()).toBe(true);
  await fireEvent.click(selectUploadedCV);
  expect(canReload()).toBe(false);
});

it('keeps the referral draft when the edge challenges a submission', async () => {
  fetchMock
    .mockResolvedValueOnce(
      Response.json({ data: { tailored: [{ id: 'default', title: 'Default tailored CV' }], has_resume: false } }),
    )
    .mockResolvedValueOnce(new Response('challenge', { status: 403, headers: { 'cf-mitigated': 'challenge' } }));
  const dialog = render(RequestReferralModal, { companySlug: 'example', companyName: 'Example', onClose: vi.fn() });
  expect(canReload()).toBe(true);
  expect(await screen.findByText('Default tailored CV')).toBeTruthy();
  expect(canReload()).toBe(true);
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
