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
vi.mock('#lib/profileAlert.js', () => ({ enableProfileAlert: h.enableProfileAlert }));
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
import { dropCv, job, parse, results, submitText, topMatches } from './onboardingSpecFixtures';

beforeEach(() => {
  session.set('id', null);
  vi.clearAllMocks();
  auth.completedAt = null;
  auth.createdAt = null;
  pageState.url = new URL('http://localhost/onboarding');
  onboardingGate.reset();
  sessionStorage.clear();
  h.api.onboardingParseCv.mockResolvedValue(parse);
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
});

describe('/onboarding', () => {
  const field = () => screen.getByLabelText('Paste your CV, or describe the job you want');
  const lastQuery = () => new URLSearchParams(h.api.onboardingMatches.mock.calls.at(-1)?.[1] as string);
  const pdf = () => new File(['%PDF'], 'cv.pdf', { type: 'application/pdf' });

  it('starts with one field, a PDF picker and a way to just browse, with no sign-in redirect', async () => {
    render(Page);
    expect(field()).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Choose a PDF' })).toBeTruthy();
    expect((screen.getByRole('button', { name: /Show jobs/ }) as HTMLButtonElement).disabled).toBe(true);
    expect(screen.getByRole('link', { name: /I just want to browse jobs/ }).getAttribute('href')).toBe('/jobs');
    // LinkedIn is no step in front of the results.
    expect(screen.queryByRole('link', { name: /LinkedIn/ })).toBeNull();
    await Promise.resolve();
    expect(h.gotoPath).not.toHaveBeenCalled();
  });

  it('reads a picked PDF, fills the panel from it and shows every match with its skills', async () => {
    render(Page);
    await dropCv();
    await results();
    expect(h.api.onboardingParseCv).toHaveBeenCalledWith(expect.any(File));
    // The panel: what the CV said, tagged with where it came from.
    expect(screen.getAllByText('Hi Ana — here’s what we read').length).toBeGreaterThan(0);
    expect(screen.getByText('from your CV')).toBeTruthy();
    expect((screen.getByLabelText('Role') as HTMLSelectElement).value).toBe('backend');
    expect(screen.getByRole('button', { name: 'Senior' }).getAttribute('aria-pressed')).toBe('true');
    expect(screen.getByText('9 yrs in CV')).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Remove go' })).toBeTruthy();
    // The search: the CV's skills rank it, the role and level filter it.
    const [skills] = h.api.onboardingMatches.mock.calls[0] as [string[], string];
    expect(skills).toEqual(['go', 'kubernetes']);
    expect(lastQuery().get('category')).toBe('backend');
    expect(lastQuery().get('posted_within_days')).toBe('7');
    // Every match the server returned, each linking to its posting, with its fit and skills.
    const rows = screen.getAllByRole('link', { name: /^Platform Engineer \d$/ });
    expect(rows).toHaveLength(topMatches.length);
    expect(rows[0]?.getAttribute('href')).toBe('/jobs/job-1');
    expect(screen.getByText('92%')).toBeTruthy();
    expect(screen.getAllByLabelText('Skills').length).toBeGreaterThan(1);
    expect(document.querySelector('[class*="blur"]')).toBeNull();
    const feed = screen.getByRole('link', { name: /See all 526 in the feed/ });
    expect(feed.getAttribute('href')).toBe(`/jobs?${h.api.onboardingMatches.mock.calls[0]?.[1]}`);
    // The ATS scorecard stays under the results.
    expect(screen.getByRole('img', { name: 'ATS score 64 out of 100, Fair' })).toBeTruthy();
    // Nothing is parked in the browser until the visitor leaves for the sign-in page.
    expect(h.draft.save).not.toHaveBeenCalled();
  });

  it('ticks through the read while it runs, with the platforms searched, then shows what it found', async () => {
    let finish: (v: unknown) => void = () => {};
    h.api.onboardingParseCv.mockReturnValue(new Promise((r) => (finish = r)));
    render(Page);
    await dropCv();
    expect(await screen.findByText('Reading your PDF')).toBeTruthy();
    expect(screen.getByText('Ranking jobs for you')).toBeTruthy();
    expect(screen.getByLabelText('In progress')).toBeTruthy();
    expect(screen.getByLabelText('Elapsed time').textContent).toBe('0:00');
    expect(h.api.listSources).toHaveBeenCalled();
    finish(parse);
    await results();
  });

  it('marks the skills a job asks for that the CV lacks', async () => {
    h.api.onboardingMatches.mockResolvedValue({
      data: [{ job: { ...job(1), skills: ['go', 'kafka'] }, match_percent: 50 }],
      meta: { total: 1, limit: 10, offset: 0 },
    });
    render(Page);
    await dropCv();
    expect(await screen.findByRole('heading', { name: '1 open job fits you' })).toBeTruthy();
    expect(screen.getByText('Missing:')).toBeTruthy();
    expect(screen.getByText('kafka')).toBeTruthy();
  });

  it('reads a PDF dropped anywhere on the page', async () => {
    render(Page);
    const files = [pdf()];
    await fireEvent.dragOver(document.body, { dataTransfer: { types: ['Files'], files } });
    expect(screen.getByText(/Drop your CV \(PDF\) to read it/)).toBeTruthy();
    await fireEvent.drop(document.body, { dataTransfer: { types: ['Files'], files } });
    await results();
    expect(h.api.onboardingParseCv).toHaveBeenCalledWith(files[0]);
  });

  it('reads pasted CV text as a CV', async () => {
    const cv = `Ana Lima\nBackend engineer\nNubank 2019–2024: Go, Kubernetes\n${'Built payment services. '.repeat(15)}`;
    render(Page);
    await submitText(cv);
    await results();
    expect(h.api.onboardingParseCv).toHaveBeenCalledWith(cv.trim());
    expect(h.api.interpretSearch).not.toHaveBeenCalled();
    expect(screen.getByText('from your CV')).toBeTruthy();
  });

  it('turns a short phrase into the panel and searches with it', async () => {
    render(Page);
    await submitText('senior Go, remote, 120k+');
    await results();
    expect(h.api.interpretSearch).toHaveBeenCalledWith('senior Go, remote, 120k+');
    expect(h.api.onboardingParseCv).not.toHaveBeenCalled();
    expect(screen.getByText('from your words')).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Remote' }).getAttribute('aria-pressed')).toBe('true');
    const [skills] = h.api.onboardingMatches.mock.calls[0] as [string[], string];
    expect(skills).toEqual(['go']);
    expect(lastQuery().get('work_mode')).toBe('remote');
    expect(lastQuery().get('seniority')).toBe('senior');
    expect(lastQuery().get('salary_min')).toBe('120000');
    // No CV, so no ATS score.
    expect(screen.queryByRole('img', { name: /ATS score/ })).toBeNull();
  });

  it('says so when a phrase does not turn into a search', async () => {
    h.api.interpretSearch.mockResolvedValue({
      summary: '',
      facets: {},
      exclude: {},
      query: '',
      unresolved: ['blah'],
      empty: true,
    });
    render(Page);
    await submitText('blah');
    expect(await screen.findByText(/We couldn’t turn that into a search/)).toBeTruthy();
    expect(h.api.onboardingMatches).not.toHaveBeenCalled();
  });

  it('asks for the PDF export instead of reading a LinkedIn link', async () => {
    render(Page);
    await fireEvent.input(field(), { target: { value: 'https://www.linkedin.com/in/ana-lima/' } });
    expect(screen.getByText(/We can't open LinkedIn links/)).toBeTruthy();
    expect((screen.getByRole('button', { name: /Show jobs/ }) as HTMLButtonElement).disabled).toBe(true);
    expect(h.api.onboardingParseCv).not.toHaveBeenCalled();
    expect(h.api.interpretSearch).not.toHaveBeenCalled();
  });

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

  it('shows a refused search with a retry, and does not retry by itself', async () => {
    render(Page);
    await dropCv();
    await results();
    h.api.onboardingMatches.mockRejectedValueOnce(new ApiError(429, 'Too many requests'));
    await fireEvent.click(screen.getByRole('button', { name: 'Remote' }));
    expect(await screen.findByText(/Too many searches at once/)).toBeTruthy();
    await new Promise((r) => setTimeout(r, 500));
    expect(h.api.onboardingMatches).toHaveBeenCalledTimes(2);
    await fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
    await waitFor(() => expect(h.api.onboardingMatches).toHaveBeenCalledTimes(3));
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

  it('widens an empty week to thirty days and says so', async () => {
    h.api.onboardingMatches
      .mockResolvedValueOnce({ data: [], meta: { total: 0, limit: 10, offset: 0 } })
      .mockResolvedValueOnce({ data: [{ job: job(3), match_percent: 60 }], meta: { total: 1, limit: 10, offset: 0 } });
    render(Page);
    await dropCv();
    expect(await screen.findByRole('heading', { name: '1 open job fits you' })).toBeTruthy();
    expect(screen.getByText('Nothing was posted in the last 7 days, so these are from the last 30.')).toBeTruthy();
    const [, wide] = h.api.onboardingMatches.mock.calls[1] as [string[], string];
    expect(new URLSearchParams(wide).get('posted_within_days')).toBe('30');
  });

  it('offers an existing account a way to sign in from the first step', () => {
    render(Page);
    const link = screen.getByRole('link', { name: 'Sign in' });
    const url = new URL(link.getAttribute('href') ?? '', 'http://x');
    expect(url.pathname).toBe('/signin');
    expect(url.searchParams.get('mode')).toBe('login');
  });

  it('lets a guest create an account without a CV, returning to where they were headed', async () => {
    pageState.url = new URL('http://localhost/onboarding?returnTo=%2Fjobs%2Fjob-1');
    render(Page);
    await fireEvent.click(screen.getByRole('button', { name: 'Create an account without a CV' }));
    const target = new URL(h.gotoPath.mock.calls.at(-1)?.[0] as string, 'http://x');
    expect(target.pathname).toBe('/signin');
    expect(target.searchParams.get('returnTo')).toBe('/jobs/job-1');
    expect(target.searchParams.get('mode')).toBeNull(); // the register form, not the login one
    expect(h.draft.save).not.toHaveBeenCalled();
    expect(onboardingGate.takeGuestSkip()).toBe(true); // what survives an OAuth round trip
  });

  it('sends an account made without a CV to the home page when no destination was given', async () => {
    render(Page);
    await fireEvent.click(screen.getByRole('button', { name: 'Create an account without a CV' }));
    const target = new URL(h.gotoPath.mock.calls.at(-1)?.[0] as string, 'http://x');
    expect(target.searchParams.get('returnTo')).toBe('/');
  });

  it('keeps the existing-account sign-in direct, returning to the destination, and marks it too', async () => {
    pageState.url = new URL('http://localhost/onboarding?returnTo=%2Fjobs%2Fjob-1');
    render(Page);
    const link = screen.getByRole('link', { name: 'Sign in' });
    const url = new URL(link.getAttribute('href') ?? '', 'http://x');
    expect(url.pathname).toBe('/signin');
    expect(url.searchParams.get('mode')).toBe('login');
    expect(url.searchParams.get('returnTo')).toBe('/jobs/job-1');
    await fireEvent.click(link);
    expect(onboardingGate.takeGuestSkip()).toBe(true);
  });

  it('drops an unsafe destination instead of following it out of the site', async () => {
    pageState.url = new URL('http://localhost/onboarding?returnTo=https%3A%2F%2Fevil.example%2F');
    render(Page);
    await fireEvent.click(screen.getByRole('link', { name: /I just want to browse jobs/ }));
    await waitFor(() => expect(h.gotoPath).toHaveBeenCalledWith('/jobs'));
  });

  it('says the daily limit is reached and offers sign-in on a 429', async () => {
    h.api.onboardingParseCv.mockRejectedValue(new ApiError(429, "You've hit today's limit for anonymous CV reads."));
    render(Page);
    await dropCv();
    expect(await screen.findByText("You've hit today's limit for anonymous CV reads.")).toBeTruthy();
    expect(screen.getByRole('link', { name: 'Sign in or create an account' })).toBeTruthy();
  });

  it('carries the CV, profile and alert for a signed-in account and lands on the feed', async () => {
    session.set('id', 7);
    render(Page);
    await dropCv();
    await results();
    await fireEvent.click(screen.getByRole('button', { name: 'Save and go to my feed' }));
    await waitFor(() => expect(h.gotoPath).toHaveBeenCalled());
    expect(h.api.putResume).toHaveBeenCalled();
    expect(h.profileStore.save.mock.calls[0]?.slice(0, 3)).toEqual([['backend'], ['go', 'kubernetes'], ['senior']]);
    expect(h.enableProfileAlert.mock.calls[0]?.[1]).toBe('email');
    expect(h.api.completeOnboarding).toHaveBeenCalled();
    expect(h.draft.clear).toHaveBeenCalled();
    expect(String(h.gotoPath.mock.calls[0]?.[0])).toMatch(/^\/jobs\?/);
  });

  it('saves the profile and alert, with no CV, for a search described in words', async () => {
    session.set('id', 7);
    render(Page);
    await submitText('senior Go, remote, 120k+');
    await results();
    await fireEvent.click(screen.getByRole('button', { name: 'Save and go to my feed' }));
    await waitFor(() => expect(h.gotoPath).toHaveBeenCalled());
    expect(h.api.putResume).not.toHaveBeenCalled();
    expect(h.profileStore.save.mock.calls[0]?.slice(0, 3)).toEqual([['backend'], ['go'], ['senior']]);
  });

  it('reports the part that did not save and keeps the visitor on the page', async () => {
    session.set('id', 7);
    h.enableProfileAlert.mockRejectedValue(new Error('subscribe failed'));
    render(Page);
    await dropCv();
    await results();
    await fireEvent.click(screen.getByRole('button', { name: 'Save and go to my feed' }));
    expect(await screen.findByText("Your account is ready, but we couldn't save the email alert.")).toBeTruthy();
    expect(h.api.putResume).toHaveBeenCalled();
    expect(h.profileStore.save).toHaveBeenCalled();
    expect(h.gotoPath).not.toHaveBeenCalled();
  });
});
