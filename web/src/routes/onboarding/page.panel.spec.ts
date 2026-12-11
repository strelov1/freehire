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
const auth = vi.hoisted(() => ({ completedAt: null as string | null, createdAt: null as string | null }));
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
}));
vi.mock('#lib/analytics.js', () => ({ track() {} }));

const h = vi.hoisted(() => ({
  api: {
    onboardingParseCv: vi.fn(),
    onboardingParseCvDictionary: vi.fn(),
    interpretSearch: vi.fn(),
    onboardingMatches: vi.fn(),
    facetCounts: vi.fn(),
    catalogScale: vi.fn(),
    listSources: vi.fn(),
    completeOnboarding: vi.fn(),
    putResume: vi.fn(),
    oauthProviders: vi.fn(),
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
import { dropCv, job, dictionaryRead, parse, results, submitText, topMatches } from './onboardingSpecFixtures';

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
  h.api.interpretSearch.mockResolvedValue({
    summary: 'Senior Go roles, remote, from 120k',
    facets: { seniority: ['senior'], skills: ['go'], work_mode: ['remote'], category: ['backend'] },
    exclude: {},
    query: '',
    salary_min: 120000,
    unresolved: [],
    empty: false,
  });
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
  h.api.oauthProviders.mockResolvedValue([]);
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

describe('/onboarding: the panel and live results', () => {
  const lastQuery = () => new URLSearchParams(h.api.onboardingMatches.mock.calls.at(-1)?.[1] as string);
  it('searches again after a panel edit, once the edits pause', async () => {
    render(Page);
    await dropCv();
    await results();
    expect(h.api.onboardingMatches).toHaveBeenCalledTimes(1);
    await fireEvent.click(screen.getByRole('button', { name: 'Remove go' }));
    await fireEvent.click(screen.getByRole('button', { name: 'Remote' }));
    // Debounced: nothing is sent at once, then one search with both edits.
    expect(h.api.onboardingMatches).toHaveBeenCalledTimes(1);
    await waitFor(() => expect(h.api.onboardingMatches).toHaveBeenCalledTimes(2));
    expect(h.api.onboardingMatches.mock.calls[1]?.[0]).toEqual(['kubernetes']);
    expect(lastQuery().get('work_mode')).toBe('remote');
    expect(screen.queryByRole('button', { name: 'Remove go' })).toBeNull();
  });

  it('never lets an older search answer over a newer one', async () => {
    let finishOld: (v: unknown) => void = () => {};
    render(Page);
    await dropCv();
    await results();
    h.api.onboardingMatches.mockReturnValueOnce(new Promise((r) => (finishOld = r)));
    h.api.onboardingMatches.mockResolvedValueOnce({
      data: [{ job: job(9, 'Newco'), match_percent: 70 }],
      meta: { total: 3, limit: 10, offset: 0 },
    });
    await fireEvent.click(screen.getByRole('button', { name: 'Remote' }));
    await waitFor(() => expect(h.api.onboardingMatches).toHaveBeenCalledTimes(2));
    const oldSignal = h.api.onboardingMatches.mock.calls[1]?.[2] as AbortSignal;
    await fireEvent.click(screen.getByRole('button', { name: 'Anywhere' }));
    expect(await screen.findByRole('heading', { name: '3 open jobs fit you' })).toBeTruthy();
    expect(oldSignal.aborted).toBe(true);
    finishOld({ data: [{ job: job(8, 'Oldco'), match_percent: 10 }], meta: { total: 99, limit: 10, offset: 0 } });
    await new Promise((r) => setTimeout(r, 20));
    expect(screen.getByRole('heading', { name: '3 open jobs fit you' })).toBeTruthy();
    expect(screen.queryByText('Platform Engineer 8')).toBeNull();
  });

  it('does not send a search identical to the last one', async () => {
    render(Page);
    await dropCv();
    await results();
    await fireEvent.click(screen.getByRole('button', { name: 'Lead' }));
    await fireEvent.click(screen.getByRole('button', { name: 'Senior' }));
    await new Promise((r) => setTimeout(r, 500));
    expect(h.api.onboardingMatches).toHaveBeenCalledTimes(1);
  });

  it('shows a refused search with a retry, hides the list it no longer answers, and does not retry by itself', async () => {
    render(Page);
    await dropCv();
    await results();
    h.api.onboardingMatches.mockRejectedValueOnce(new ApiError(429, 'Too many requests'));
    await fireEvent.click(screen.getByRole('button', { name: 'Remote' }));
    expect(await screen.findByText(/Too many searches at once/)).toBeTruthy();
    expect(screen.queryByRole('link', { name: /^Platform Engineer \d$/ })).toBeNull();
    await new Promise((r) => setTimeout(r, 500));
    expect(h.api.onboardingMatches).toHaveBeenCalledTimes(2);
    await fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
    await results();
    expect(h.api.onboardingMatches).toHaveBeenCalledTimes(3);
  });

  it('adds a skill as its canonical tag', async () => {
    render(Page);
    await dropCv();
    await results();
    const add = screen.getByLabelText('Add a skill') as HTMLInputElement;
    await waitFor(() => expect(add.disabled).toBe(false)); // the alias dictionary has loaded
    await fireEvent.input(add, { target: { value: 'C++' } });
    await fireEvent.submit(add.closest('form') as HTMLFormElement);
    expect(screen.getByRole('button', { name: 'Remove cpp' })).toBeTruthy();
    await waitFor(() => expect(h.api.onboardingMatches).toHaveBeenCalledTimes(2));
    expect(h.api.onboardingMatches.mock.calls[1]?.[0]).toEqual(['go', 'kubernetes', 'cpp']);
  });

  it('stops adding skills at the match search’s limit', async () => {
    h.api.onboardingParseCv.mockResolvedValue({ ...parse, skills: Array.from({ length: 50 }, (_, i) => `s${i}`) });
    render(Page);
    await dropCv();
    await results();
    expect((screen.getByLabelText('Add a skill') as HTMLInputElement).disabled).toBe(true);
    expect(screen.getByText(/Up to 50 skills/)).toBeTruthy();
  });

  it('says what a phrase asked for that the panel does not apply', async () => {
    h.api.interpretSearch.mockResolvedValue({
      summary: '',
      facets: { skills: ['go'], work_mode: ['remote'] },
      exclude: {},
      query: '',
      visa_sponsorship: true,
      unresolved: ['fintech vibes'],
      empty: false,
    });
    render(Page);
    await submitText('go remote with visa, fintech vibes');
    await results();
    // Outside the fold, so it shows with the panel folded on a phone.
    expect(screen.getByText('Not applied:').closest('.hidden')).toBeNull();
    expect(screen.getByText(/fintech vibes, visa sponsorship/)).toBeTruthy();
  });

  it('offers the roles the catalogue holds for the skills, with their open jobs', async () => {
    h.api.facetCounts.mockResolvedValue({
      total: 9000,
      facets: { category: { backend: 2019, fullstack: 3411, devops: 0 } },
      stats: {},
    });
    render(Page);
    await dropCv();
    await results();
    expect(await screen.findByRole('option', { name: 'Full-Stack · 3,411 jobs' })).toBeTruthy();
    expect(screen.getByRole('option', { name: 'Backend · 2,019 jobs' })).toBeTruthy();
    const asked = h.api.facetCounts.mock.calls.at(-1)?.[0] as URLSearchParams;
    expect(asked.get('skills')).toBe('go,kubernetes');
    expect(asked.has('category')).toBe(false);
  });

  it('folds the panel to one line with Edit on a phone', async () => {
    render(Page);
    await dropCv();
    await results();
    expect(screen.getByTestId('panel-summary').textContent).toBe('Senior · Backend · go, kubernetes');
    expect(screen.getByRole('button', { name: 'Edit' })).toBeTruthy();
  });
});
