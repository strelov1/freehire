import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { SvelteMap } from 'svelte/reactivity';
import { beforeEach, describe, expect, it, vi } from 'vitest';

const session = new SvelteMap<string, number | null>();
vi.mock('$app/env', () => ({ browser: false, PUBLIC_OPEN_WITHIN: '' }));
const pageState = vi.hoisted(() => ({
  data: { locale: 'en' },
  url: new URL('http://localhost/onboarding'),
  state: {},
}));
vi.mock('$app/state', () => ({ page: pageState }));
vi.mock('$app/paths', () => ({
  resolve: (p: string, params?: { slug: string }) => (params ? p.replace('[slug]', params.slug) : p),
  base: '',
  assets: '',
}));
vi.mock('$app/navigation', () => ({ afterNavigate() {}, goto: vi.fn(), invalidateAll: vi.fn() }));
const auth = vi.hoisted(() => ({
  completedAt: null as string | null,
  createdAt: null as string | null,
  signInWithCode: vi.fn(),
}));
vi.mock('#lib/auth.svelte.js', () => ({
  isAuthenticated: () => session.get('id') != null,
  currentUser: () =>
    session.get('id') == null
      ? null
      : {
          id: session.get('id'),
          onboarding_completed_at: auth.completedAt,
          created_at: auth.createdAt ?? new Date().toISOString(),
        },
  signInWithCode: auth.signInWithCode,
}));
vi.mock('#lib/analytics.js', () => ({ track() {} }));

const h = vi.hoisted(() => ({
  api: {
    onboardingParseCv: vi.fn(),
    onboardingParseCvDictionary: vi.fn(),
    onboardingMatches: vi.fn(),
    facetCounts: vi.fn(),
    catalogScale: vi.fn(),
    listSources: vi.fn(),
    completeOnboarding: vi.fn(),
    putResume: vi.fn(),
    requestSignInCode: vi.fn(),
    listViewedSlugs: async () => [],
    listSavedSlugs: async () => [],
    listDismissedSlugs: async () => [],
    listAppliedCompanySlugs: async () => [],
  },
  draft: { load: vi.fn(), save: vi.fn(), clear: vi.fn() },
  profileStore: {
    profile: null as unknown,
    loaded: true,
    ensureLoaded: vi.fn(),
    save: vi.fn(),
  },
  savedSearches: { items: [], ensureLoaded: vi.fn() },
  screening: { save: vi.fn() },
  enableProfileAlert: vi.fn(),
  gotoPath: vi.fn(),
}));
vi.mock('#lib/api.js', async (importOriginal) => ({
  ...(await importOriginal<typeof import('#lib/api.js')>()),
  api: h.api,
}));
vi.mock('#lib/onboardingDraft.js', async (importOriginal) => ({
  ...(await importOriginal<typeof import('#lib/onboardingDraft.js')>()),
  onboardingDraft: h.draft,
}));
vi.mock('#lib/profile.svelte.js', () => ({ profileStore: h.profileStore }));
vi.mock('#lib/savedSearches.svelte.js', () => ({ savedSearches: h.savedSearches }));
vi.mock('#lib/screening.svelte.js', () => ({ screeningStore: h.screening }));
vi.mock('#lib/profileAlert.js', async (importOriginal) => ({
  ...(await importOriginal<typeof import('#lib/profileAlert.js')>()),
  enableProfileAlert: h.enableProfileAlert,
}));
vi.mock('#lib/profileAlertSync.js', () => ({ syncProfileAlert: async () => {} }));
vi.mock('#lib/resume.svelte.js', () => ({ resumeStore: { noteUpload() {} } }));
vi.mock('#lib/gotoPath.js', () => ({ gotoPath: h.gotoPath }));
// The read's reveal holds the results back a beat in the browser; not here.
vi.mock('#lib/onboardingReading.js', async (importOriginal) => ({
  ...(await importOriginal<typeof import('#lib/onboardingReading.js')>()),
  REVEAL_MS: 0,
}));

import { ApiError } from '#lib/api.js';
import { onboardingGate } from '#lib/onboardingGate.svelte.js';
import Page from './+page.svelte';
import { dropCv, dictionaryRead, parse, results, topMatches } from './onboardingSpecFixtures';

beforeEach(() => {
  session.set('id', null);
  vi.clearAllMocks();
  auth.completedAt = null;
  auth.createdAt = null;
  pageState.url = new URL('http://localhost/onboarding');
  onboardingGate.reset();
  sessionStorage.clear();
  h.api.onboardingParseCv.mockResolvedValue(parse);
  h.api.onboardingParseCvDictionary.mockResolvedValue(dictionaryRead);
  h.api.facetCounts.mockResolvedValue({ total: 900, facets: { category: { backend: 600, devops: 300 } }, stats: {} });
  h.api.onboardingMatches.mockResolvedValue({ data: topMatches, meta: { total: 526, limit: 10, offset: 0 } });
  h.api.catalogScale.mockResolvedValue({
    open_jobs: 100,
    unique_open_jobs: 90,
    companies: 10,
    sources: 0,
    ats_platforms: 5,
    telegram_channels: 0,
    computed_at: '',
    exact: true,
  });
  h.api.listSources.mockResolvedValue([
    { source: 'workday', kind: 'ats', jobs: { open: 900_000, browsable: 808_000 } },
    { source: 'greenhouse', kind: 'ats', jobs: { open: 200_000, browsable: 168_000 } },
  ]);
  h.api.completeOnboarding.mockResolvedValue(undefined);
  h.api.putResume.mockResolvedValue({ enabled: true, present: true });
  h.draft.load.mockResolvedValue(null);
  h.draft.save.mockResolvedValue(undefined);
  h.draft.clear.mockResolvedValue(undefined);
  h.profileStore.profile = null;
  h.profileStore.save.mockImplementation(async (specializations: string[], skills: string[], seniorities: string[]) => {
    const saved = { specializations, skills, seniorities, excluded_skills: [], location_preferences: null };
    h.profileStore.profile = saved;
    return saved;
  });
  h.enableProfileAlert.mockResolvedValue(undefined);
  h.screening.save.mockResolvedValue(undefined);
});

describe('/onboarding: saving and drafts', () => {
  const draftOf = (over: Record<string, unknown> = {}) => ({
    file: new Blob(['%PDF'], { type: 'application/pdf' }),
    fileName: 'cv.pdf',
    parse,
    panel: {
      role: 'backend',
      level: 'senior',
      skills: ['go', 'kubernetes'],
      where: 'remote',
      country: 'br',
      region: '',
      salaryMin: null,
      currency: 'USD',
    },
    savedAt: Date.now(),
    ...over,
  });

  it('asks before saving into an old account that was never marked onboarded', async () => {
    session.set('id', 7);
    auth.createdAt = '2025-06-01T00:00:00Z';
    h.draft.load.mockResolvedValue(draftOf({ pendingSignupAt: Date.now() - 60_000 }));
    render(Page);
    expect(await screen.findByRole('button', { name: /Save and go to my feed/ })).toBeTruthy();
    expect(h.api.putResume).not.toHaveBeenCalled();
    expect(h.profileStore.save).not.toHaveBeenCalled();
  });

  it('carries a draft into the account a sign-up from it just created', async () => {
    session.set('id', 7);
    h.draft.load.mockResolvedValue(draftOf({ pendingSignupAt: Date.now() - 60_000 }));
    render(Page);
    await waitFor(() => expect(h.gotoPath).toHaveBeenCalled());
    expect(h.api.putResume).toHaveBeenCalled();
    expect(h.api.onboardingParseCv).not.toHaveBeenCalled();
  });

  // Visitor A left the sign-in page without signing up; B, at the same browser, signs up
  // later. A's draft is read back (and deleted) on A's return, so nothing reaches B.
  it('reads back a sign-up left on the sign-in page once, and keeps nothing for later', async () => {
    h.draft.load.mockResolvedValue(draftOf({ pendingSignupAt: Date.now() - 60_000 }));
    render(Page);
    expect(await screen.findByText(/Ana/)).toBeTruthy();
    expect(h.draft.clear).toHaveBeenCalled();
    expect(h.draft.save).not.toHaveBeenCalled();
    expect(h.api.putResume).not.toHaveBeenCalled();
  });

  // A shared browser: somebody ran the flow signed out, then somebody else signed in.
  it('never carries or shows a draft no sign-up was started from', async () => {
    session.set('id', 7);
    h.draft.load.mockResolvedValue(draftOf());
    render(Page);
    await waitFor(() => expect(h.draft.clear).toHaveBeenCalled());
    expect(h.api.putResume).not.toHaveBeenCalled();
    expect(h.profileStore.save).not.toHaveBeenCalled();
    expect(h.enableProfileAlert).not.toHaveBeenCalled();
    expect(screen.queryByText(/Ana/)).toBeNull();
    expect(screen.getByLabelText('Paste your CV, or describe the job you want')).toBeTruthy();
  });

  it('only offers to save a fresh sign-up into an account that existed before', async () => {
    session.set('id', 7);
    auth.completedAt = '2026-01-01T00:00:00Z';
    auth.createdAt = '2025-06-01T00:00:00Z';
    h.draft.load.mockResolvedValue(draftOf({ pendingSignupAt: Date.now() - 60_000 }));
    render(Page);
    expect(await screen.findByRole('button', { name: 'Save and go to my feed' })).toBeTruthy();
    expect(h.api.putResume).not.toHaveBeenCalled();
  });

  it('keeps every draft it saves storable — IndexedDB refuses a reactive proxy', async () => {
    render(Page);
    await dropCv();
    await results();
    await fireEvent.click(await screen.findByRole('button', { name: 'Other ways to sign up' }));
    await waitFor(() => expect(h.gotoPath).toHaveBeenCalled());
    // structuredClone is the algorithm IndexedDB stores with: a Svelte $state proxy in the
    // draft makes it throw DataCloneError, and the save (with its sign-up mark) is lost.
    for (const [draft] of h.draft.save.mock.calls) expect(() => structuredClone(draft)).not.toThrow();
    const marked = h.draft.save.mock.calls.at(-1)?.[0] as { panel: { skills: string[] } };
    expect(marked.panel.skills).toEqual(['go', 'kubernetes']);
  });

  /** Saving from the banner: the email, then the mailed code, without leaving the page. */
  async function saveWithCode(created: boolean) {
    h.api.requestSignInCode.mockResolvedValue(undefined);
    auth.signInWithCode.mockImplementation(async () => {
      session.set('id', 7);
      return { created };
    });
    render(Page);
    await dropCv();
    await results();
    await fireEvent.input(screen.getByRole('textbox', { name: 'Email' }), { target: { value: 'me@example.com' } });
    await fireEvent.click(screen.getByRole('button', { name: 'Save my matches' }));
    await waitFor(() => expect(h.api.requestSignInCode).toHaveBeenCalledWith('me@example.com'));
    await fireEvent.input(await screen.findByRole('textbox', { name: 'Code from the email' }), {
      target: { value: '123456' },
    });
    await fireEvent.click(screen.getByRole('button', { name: 'Sign in' }));
    await waitFor(() => expect(auth.signInWithCode).toHaveBeenCalledWith('me@example.com', '123456'));
  }

  it('signs a guest up in place with a mailed code and carries the results into the new account', async () => {
    await saveWithCode(true);
    await waitFor(() => expect(h.api.putResume).toHaveBeenCalled());
    expect(h.draft.save).not.toHaveBeenCalled();
  });

  it('only offers to save into an account that existed before the code signed in', async () => {
    await saveWithCode(false);
    expect(await screen.findByRole('button', { name: 'Save and go to my feed' })).toBeTruthy();
    expect(h.api.putResume).not.toHaveBeenCalled();
    // Shown means done, as on arrival: the header must not send the account back here.
    expect(h.api.completeOnboarding).toHaveBeenCalled();
    expect(onboardingGate.dismissed).toBe(true);
    // Shown means done, as on arrival: the header must not send the account back here.
    expect(h.api.completeOnboarding).toHaveBeenCalled();
    expect(onboardingGate.dismissed).toBe(true);
  });

  it('marks the draft and sends the visitor to the sign-in page, which brings them back', async () => {
    render(Page);
    await dropCv();
    await results();
    await fireEvent.click(await screen.findByRole('button', { name: 'Other ways to sign up' }));
    await waitFor(() => expect(h.gotoPath).toHaveBeenCalled());
    const marked = h.draft.save.mock.calls.at(-1)?.[0] as { pendingSignupAt?: number };
    expect(marked.pendingSignupAt).toBeTypeOf('number');
    const target = new URL(h.gotoPath.mock.calls.at(-1)?.[0] as string, 'http://x');
    expect(target.pathname).toBe('/signin');
    expect(target.searchParams.get('returnTo')).toBe('/onboarding');
    expect(h.api.putResume).not.toHaveBeenCalled();
  });

  it('clears the draft and dismisses the gate once every step was tried, even with a failure', async () => {
    session.set('id', 7);
    h.enableProfileAlert.mockRejectedValue(new Error('subscribe failed'));
    render(Page);
    await dropCv();
    await results();
    await fireEvent.click(await screen.findByRole('button', { name: 'Save and go to my feed' }));
    expect(await screen.findByText(/couldn't save the email alert/)).toBeTruthy();
    expect(h.draft.clear).toHaveBeenCalled();
    expect(onboardingGate.dismissed).toBe(true);
    expect((screen.getByRole('button', { name: 'Remove go' }) as HTMLButtonElement).disabled).toBe(true);
  });

  it('reports the CV as not saved when storing it fails', async () => {
    session.set('id', 7);
    h.api.putResume.mockRejectedValue(new ApiError(501, 'résumé storage is not available'));
    render(Page);
    await dropCv();
    await results();
    await fireEvent.click(await screen.findByRole('button', { name: 'Save and go to my feed' }));
    expect(await screen.findByText("Your account is ready, but we couldn't save your CV.")).toBeTruthy();
    expect(h.gotoPath).not.toHaveBeenCalled();
  });

  it('lets a signed-in visitor skip to where they were headed', async () => {
    session.set('id', 7);
    pageState.url = new URL('http://localhost/onboarding?returnTo=%2Fjobs%2Fjob-1');
    render(Page);
    await fireEvent.click(screen.getByRole('link', { name: 'Skip for now' }));
    await waitFor(() => expect(h.gotoPath).toHaveBeenCalledWith('/jobs/job-1'));
  });

  it('lets a guest leave for the jobs from the results', async () => {
    render(Page);
    await dropCv();
    await results();
    await fireEvent.click(screen.getByRole('link', { name: /I just want to browse jobs/ }));
    await waitFor(() => expect(h.gotoPath).toHaveBeenCalledWith('/jobs'));
  });

  it('does not go to sign-in when the guest skips while the draft is saving', async () => {
    let finish: (v: unknown) => void = () => {};
    render(Page);
    await dropCv();
    await results();
    h.draft.save.mockReturnValue(new Promise((r) => (finish = r)));
    await fireEvent.click(await screen.findByRole('button', { name: 'Other ways to sign up' }));
    await fireEvent.click(screen.getByRole('link', { name: /I just want to browse jobs/ }));
    finish(undefined);
    await new Promise((r) => setTimeout(r, 20));
    expect(h.gotoPath.mock.calls.map((c) => c[0])).toEqual(['/jobs']);
    expect(h.draft.clear).toHaveBeenCalled();
  });

  it('keeps the draft when "Other ways to sign up" is clicked twice', async () => {
    let finish: (v: unknown) => void = () => {};
    const { unmount } = render(Page);
    await dropCv();
    await results();
    h.draft.save.mockReturnValue(new Promise((r) => (finish = r)));
    h.gotoPath.mockImplementationOnce(async () => unmount()); // the sign-in page replaces this one
    const save = await screen.findByRole('button', { name: 'Other ways to sign up' });
    await fireEvent.click(save);
    await fireEvent.click(save);
    finish(undefined);
    await waitFor(() => expect(h.gotoPath).toHaveBeenCalled());
    expect(h.draft.clear).not.toHaveBeenCalled();
  });

  it('goes back where the visitor was headed after saving', async () => {
    session.set('id', 7);
    pageState.url = new URL('http://localhost/onboarding?returnTo=%2Fjobs%2Fjob-1');
    render(Page);
    await dropCv();
    await results();
    await fireEvent.click(await screen.findByRole('button', { name: 'Save and go to my feed' }));
    await waitFor(() => expect(h.gotoPath).toHaveBeenCalledWith('/jobs/job-1'));
  });

  it('keeps where the visitor was headed through the sign-in page', async () => {
    pageState.url = new URL('http://localhost/onboarding?returnTo=%2Fjobs%2Fjob-1');
    render(Page);
    await dropCv();
    await results();
    await fireEvent.click(await screen.findByRole('button', { name: 'Other ways to sign up' }));
    await waitFor(() => expect(h.gotoPath).toHaveBeenCalled());
    const signin = new URL(h.gotoPath.mock.calls.at(-1)?.[0] as string, 'http://x');
    const back = new URL(signin.searchParams.get('returnTo') ?? '', 'http://x');
    expect(back.pathname).toBe('/onboarding');
    expect(back.searchParams.get('returnTo')).toBe('/jobs/job-1');
  });

  it('stays where the visitor went if they leave while saving', async () => {
    session.set('id', 7);
    let finish: (v: unknown) => void = () => {};
    h.api.putResume.mockReturnValue(new Promise((r) => (finish = r)));
    const { unmount } = render(Page);
    await dropCv();
    await results();
    await fireEvent.click(await screen.findByRole('button', { name: 'Save and go to my feed' }));
    unmount();
    finish({ enabled: true, present: true });
    await new Promise((r) => setTimeout(r, 20));
    expect(h.gotoPath).not.toHaveBeenCalled();
  });

  it('shows no match figures for a CV with no recognised skills', async () => {
    h.api.onboardingParseCv.mockResolvedValue({ ...parse, skills: [] });
    render(Page);
    await dropCv();
    await results();
    expect(screen.queryByText('92%')).toBeNull();
    expect(screen.queryByText('fit')).toBeNull();
  });
});
