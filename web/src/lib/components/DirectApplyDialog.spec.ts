import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { DirectApplyForm } from '#lib/types.js';
import DirectApplyDialog from './DirectApplyDialog.svelte';

const { getDirectApplyForm, sendDirectApplication, listCvs } = vi.hoisted(() => ({
  getDirectApplyForm: vi.fn(),
  sendDirectApplication: vi.fn(async (_slug: string, _body: object) => {}),
  listCvs: vi.fn(async () => []),
}));
vi.mock('#lib/api.js', () => ({
  ApiError: class extends Error {},
  RESUME_MAX_MB: 10,
  api: { getDirectApplyForm, sendDirectApplication, listCvs },
}));

const form = (cvs: DirectApplyForm['cvs']): DirectApplyForm => ({
  company_name: 'Acme',
  questions: [],
  open: true,
  applied: false,
  prefill: {},
  cvs,
});
const tailored = { id: 'cv-1', title: 'Engineer at Acme CV' };

beforeEach(() => vi.clearAllMocks());

function open(cvs: DirectApplyForm['cvs']) {
  getDirectApplyForm.mockResolvedValue(form(cvs));
  const onTailor = vi.fn();
  render(DirectApplyDialog, { slug: 'acme-job', title: 'Engineer', onClose: vi.fn(), onSent: vi.fn(), onTailor });
  return { onTailor };
}

const send = async () => {
  await fireEvent.click(screen.getByRole('button', { name: 'Send application' }));
  await waitFor(() => expect(sendDirectApplication).toHaveBeenCalledOnce());
  return sendDirectApplication.mock.calls[0]?.[1];
};

// The dialog sends the CV tailored for THIS vacancy or the uploaded CV — never a pick from
// every CV the candidate owns, which once led with one tailored for another vacancy.
describe('DirectApplyDialog CV choice', () => {
  it('attaches the tailored CV by itself and sends it, without listing every CV', async () => {
    open({ tailored, has_resume: true });
    expect(await screen.findByText(tailored.title)).toBeTruthy();
    expect(await send()).toEqual({ cv_id: 'cv-1', answers: {}, note: undefined });
    expect(listCvs).not.toHaveBeenCalled();
  });

  it('sends the uploaded CV when the candidate picks it instead', async () => {
    open({ tailored, has_resume: true });
    await fireEvent.click(await screen.findByRole('button', { name: 'Send my uploaded CV instead' }));
    expect(await send()).toEqual({ resume: true, answers: {}, note: undefined });
  });

  it('offers both ways in when there is neither', async () => {
    const { onTailor } = open({ tailored: null, has_resume: false });
    expect(await screen.findByRole('button', { name: 'Upload my CV' })).toBeTruthy();
    await fireEvent.click(screen.getByRole('button', { name: 'Tailor my CV for this vacancy' }));
    expect(onTailor).toHaveBeenCalledOnce();
  });
});
