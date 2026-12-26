import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { tick } from 'svelte';
import { beforeEach, describe, expect, it, vi } from 'vitest';

// /roast mounted: a reader who is already signed in is not asked to sign in for the AI review.

const h = vi.hoisted(() => ({
  api: { roastCv: vi.fn() },
  draft: { take: vi.fn(), save: vi.fn(), clear: vi.fn() },
  goto: vi.fn(),
  signedIn: false,
}));

vi.mock('$app/env', () => ({ browser: true }));
vi.mock('$app/navigation', () => ({ goto: h.goto }));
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
  h.api.roastCv.mockResolvedValue(RESULT);
  h.draft.clear.mockResolvedValue(undefined);
  h.draft.save.mockResolvedValue(undefined);
});

async function dropCv() {
  const input = document.querySelector('input[type=file]') as HTMLInputElement;
  const file = new File(['%PDF'], 'cv.pdf', { type: 'application/pdf' });
  await fireEvent.change(input, { target: { files: [file] } });
}

describe('/roast', () => {
  it('sends a visitor without an account to sign up for the AI review', async () => {
    render(Page);
    await dropCv();
    await fireEvent.click(await screen.findByRole('button', { name: 'Sign in' }));
    await waitFor(() => expect(h.goto).toHaveBeenCalledTimes(1));
    // The register form (no `mode`), landing on the page the call to action promises: this
    // audience has no account to log into, and returning here would lose the upload.
    const target = new URL(String(h.goto.mock.calls[0]?.[0]), 'http://localhost');
    expect(target.pathname).toBe('/signin');
    expect(target.searchParams.get('mode')).toBeNull();
    expect(target.searchParams.get('returnTo')).toBe('/my/profile/cv-readiness');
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

const scoped = (role: string, overall: number) => ({
  ...RESULT,
  report: { ...RESULT.report, overall },
  role,
  market_scoped: true,
});
const picker = () => screen.getByTestId('roast-role-change') as HTMLSelectElement;
const pickRole = (value: string) => fireEvent.change(picker(), { target: { value } });

describe('/roast reading', () => {
  it('offers the drop zone to a visitor with no session', () => {
    render(Page);
    expect(screen.getByTestId('roast-dropzone')).toBeTruthy();
  });

  it('names the role and offers a change control together', async () => {
    h.api.roastCv.mockResolvedValue(scoped('backend', 52));
    render(Page);
    await dropCv();
    expect((await screen.findByTestId('roast-role')).textContent).toContain('Backend');
    expect(picker().value).toBe('backend');
    expect(screen.queryByTestId('roast-role-unscoped')).toBeNull();
  });

  it('says the reading is unscoped instead of presenting an empty role as a real one', async () => {
    render(Page);
    await dropCv();
    expect(await screen.findByTestId('roast-role-unscoped')).toBeTruthy();
    expect(screen.queryByTestId('roast-role')).toBeNull();
  });

  it('never shows a zero when the market is unavailable', async () => {
    render(Page);
    await dropCv();
    expect(await screen.findByTestId('roast-market-unavailable')).toBeTruthy();
    expect(screen.queryByText(/skills reach/)).toBeNull();
  });
});

describe('/roast role change', () => {
  beforeEach(() => h.api.roastCv.mockResolvedValue(scoped('backend', 52)));

  async function upload() {
    render(Page);
    await dropCv();
    await screen.findByTestId('roast-role');
  }

  // Without the guard a stale response lands last and overwrites the new CV's report with
  // the old CV's re-scored one.
  it('does not let a slow role change overwrite a newer upload', async () => {
    await upload();
    const stale = Promise.withResolvers<ReturnType<typeof scoped>>();
    h.api.roastCv.mockReturnValueOnce(stale.promise).mockResolvedValue(scoped('frontend', 61));
    await pickRole('devops');
    await dropCv();
    await waitFor(() => expect(picker().value).toBe('frontend'));
    stale.resolve(scoped('devops', 10));
    await stale.promise;
    await tick();
    expect(picker().value).toBe('frontend');
  });

  // The hourly budget is shared with the upload, so it can be spent by the time the picker
  // is used. The reading stays, and the picker must not show a role it was never scored against.
  it('says a role change failed and puts the picker back', async () => {
    await upload();
    h.api.roastCv.mockRejectedValueOnce(new Error('network'));
    await pickRole('devops');
    expect((await screen.findByRole('alert')).textContent).toContain('Could not change role. Please try again.');
    expect(picker().value).toBe('backend');
    expect(screen.getByTestId('roast-role')).toBeTruthy();
  });
});
