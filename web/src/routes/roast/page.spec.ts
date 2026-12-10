import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { beforeEach, describe, expect, it, vi } from 'vitest';

// /roast mounted: the CV onboarding hands over is checked on arrival, and a reader who is
// already signed in is not asked to sign in for the AI review.

const h = vi.hoisted(() => ({
  api: { roastCv: vi.fn() },
  handoff: { take: vi.fn(), save: vi.fn(), clear: vi.fn() },
  draft: { take: vi.fn(), save: vi.fn(), clear: vi.fn() },
  handoffIds: [] as string[],
  goto: vi.fn(),
  signedIn: false,
}));

vi.mock('$app/env', () => ({ browser: true }));
vi.mock('$app/navigation', () => ({
  goto: h.goto,
  replaceState: (url: URL | string, state: object) => history.replaceState(state, '', url),
}));
vi.mock('$app/state', () => ({
  page: {
    data: {},
    state: {},
    get url() {
      return new URL(location.href);
    },
  },
}));
vi.mock('$app/paths', () => ({ resolve: (path: string) => path, base: '', assets: '' }));
vi.mock('#lib/auth.svelte.js', () => ({ isAuthenticated: () => h.signedIn, currentUser: () => null }));
vi.mock('#lib/api.js', async (importOriginal) => ({
  ...(await importOriginal<typeof import('#lib/api.js')>()),
  api: h.api,
}));
vi.mock('#lib/roastDraft.js', async (importOriginal) => ({
  ...(await importOriginal<typeof import('#lib/roastDraft.js')>()),
  roastDraft: h.draft,
  roastHandoff: (id: string) => {
    h.handoffIds.push(id);
    return h.handoff;
  },
}));
vi.mock('#lib/components/Seo.svelte', () => ({ default: () => {} }));
vi.mock('#lib/components/ATSReportView.svelte', () => ({ default: () => {} }));

import Page from './+page.svelte';

const RESULT = {
  report: {
    overall: 52,
    potential: 70,
    categories: [],
    strong_keywords: [],
    recommended_keywords: [],
    reviewed: false,
  },
  role: '',
  market_scoped: false,
  market_available: false,
};

beforeEach(() => {
  vi.clearAllMocks();
  h.signedIn = false;
  h.handoffIds.length = 0;
  history.replaceState({}, '', '/roast');
  h.api.roastCv.mockResolvedValue(RESULT);
  h.handoff.take.mockResolvedValue(null);
  h.draft.clear.mockResolvedValue(undefined);
  h.draft.save.mockResolvedValue(undefined);
});

async function dropCv() {
  const input = document.querySelector('input[type=file]') as HTMLInputElement;
  const file = new File(['%PDF'], 'cv.pdf', { type: 'application/pdf' });
  await fireEvent.change(input, { target: { files: [file] } });
}

describe('/roast', () => {
  it('checks the CV onboarding handed over, without asking for it again', async () => {
    history.replaceState({}, '', '/roast?handoff=abc');
    h.handoff.take.mockResolvedValue({
      cv: new Blob(['%PDF'], { type: 'application/pdf' }),
      fileName: 'me.pdf',
      savedAt: Date.now(),
    });
    render(Page);
    await waitFor(() => expect(h.api.roastCv).toHaveBeenCalledTimes(1));
    // The record the link named, not whichever handoff happens to be in the browser.
    expect(h.handoffIds).toEqual(['abc']);
    const sent = h.api.roastCv.mock.calls[0]?.[0] as File;
    expect(sent).toBeInstanceOf(File);
    expect(sent.name).toBe('me.pdf');
    // A reload does not wait for a CV that was already taken.
    expect(location.search).toBe('');
  });

  it('waits a moment for a handoff still being written', async () => {
    history.replaceState({}, '', '/roast?handoff=abc');
    h.handoff.take
      .mockResolvedValueOnce(null)
      .mockResolvedValueOnce({ cv: 'pasted CV', fileName: '', savedAt: Date.now() });
    render(Page);
    await waitFor(() => expect(h.api.roastCv).toHaveBeenCalledWith('pasted CV'), { timeout: 2000 });
  });

  it('stops waiting for a handoff once the page is left', async () => {
    history.replaceState({}, '', '/roast?handoff=abc');
    const { unmount } = render(Page);
    await waitFor(() => expect(h.handoff.take).toHaveBeenCalledTimes(1));
    unmount();
    h.handoff.take.mockResolvedValue({ cv: 'late CV', fileName: '', savedAt: Date.now() });
    await new Promise((r) => setTimeout(r, 500));
    expect(h.handoff.take).toHaveBeenCalledTimes(1);
    expect(h.api.roastCv).not.toHaveBeenCalled();
  });

  it('reads no handoff on a plain visit', async () => {
    render(Page);
    expect(await screen.findByRole('button', { name: 'Choose a PDF' })).toBeTruthy();
    expect(h.handoff.take).not.toHaveBeenCalled();
    expect(h.api.roastCv).not.toHaveBeenCalled();
  });

  it('sends a visitor without an account to sign up for the AI review', async () => {
    render(Page);
    await dropCv();
    await fireEvent.click(await screen.findByRole('button', { name: 'Sign in' }));
    await waitFor(() => expect(h.goto).toHaveBeenCalledTimes(1));
    expect(String(h.goto.mock.calls[0]?.[0])).toContain('/signin');
  });

  it('takes a signed-in reader straight to the AI review, not to sign-in', async () => {
    h.signedIn = true;
    render(Page);
    await dropCv();
    expect(await screen.findByText(/^Get an AI review of your CV/)).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'Sign in' })).toBeNull();
    await fireEvent.click(screen.getByRole('button', { name: 'Get an AI review' }));
    await waitFor(() => expect(h.goto).toHaveBeenCalledWith('/my/profile/cv-readiness'));
    expect(h.draft.save).toHaveBeenCalledWith(expect.objectContaining({ fileName: 'cv.pdf' }));
  });
});
