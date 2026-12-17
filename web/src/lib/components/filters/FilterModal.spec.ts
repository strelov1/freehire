import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { SvelteMap } from 'svelte/reactivity';
import { FilterStore } from '#lib/filters.js';
import type { UserProfile } from '#lib/types.js';
import FilterModal from './FilterModal.svelte';

const session = new SvelteMap<string, number | null>();
let profile: UserProfile | null;
vi.mock('$app/env', () => ({ browser: false, PUBLIC_OPEN_WITHIN: '' }));
vi.mock('$app/state', () => ({
  page: { data: { locale: 'en' }, url: new URL('http://localhost/jobs'), state: {} },
}));
vi.mock('$app/paths', () => ({ resolve: (p: string) => p, base: '', assets: '' }));
vi.mock('$app/navigation', () => ({ afterNavigate() {}, goto: vi.fn(), replaceState: vi.fn() }));
vi.mock('#lib/auth.svelte.js', () => ({
  isAuthenticated: () => session.get('id') != null,
  currentUser: () => (session.get('id') == null ? null : { id: session.get('id') }),
}));
vi.mock('#lib/analytics.js', () => ({ track() {} }));
vi.mock('#lib/profile.svelte.js', () => ({
  profileStore: {
    get profile() {
      return profile;
    },
    loaded: true,
    ensureLoaded() {},
  },
}));
vi.mock('#lib/notifications.svelte.js', () => ({
  notifications: { telegram: { enabled: false }, ensureLoaded() {} },
}));
vi.mock('#lib/api.js', () => ({
  ApiError: class extends Error {},
  api: {
    listCompanies: async () => ({ items: [] }),
    searchCities: async () => [],
  },
}));
vi.mock('./AiFilterButton.svelte', () => ({ default() {} }));

beforeEach(() => {
  session.set('id', 7);
  profile = null;
});

describe('Apply my profile', () => {
  it.each([
    { cv: { total_years: 4 }, label: 'Up to 4 years', max: '4', withoutLevelOnly: null, includeUnspecified: 'true' },
    { cv: { total_years: 0 }, label: 'No experience', max: '0', withoutLevelOnly: null, includeUnspecified: 'true' },
    { cv: {}, label: 'Up to 2 years', max: '2', withoutLevelOnly: 'true', includeUnspecified: null },
  ])(
    'applies $label with the correct experience scope',
    async ({ cv, label, max, withoutLevelOnly, includeUnspecified }) => {
      profile = {
        specializations: [],
        skills: [],
        seniorities: ['junior'],
        excluded_skills: [],
        excluded_sources: [],
        excluded_companies: [],
        titles: [],
        job_languages: [],
        location_preferences: null,
        derived_location: null,
        cv,
        created_at: null,
        updated_at: null,
      };
      const store = new FilterStore();
      render(FilterModal, { store, savedSearches: true, open: true, onClose() {} });
      await fireEvent.click(screen.getByRole('button', { name: 'Apply my profile' }));
      await fireEvent.click(screen.getByRole('button', { name: /^Experience/ }));
      const slider = screen.getByRole('slider', { name: 'Maximum years of experience' });
      expect(slider.getAttribute('aria-valuetext')).toBe(label);
      expect(slider).not.toHaveProperty('value', slider.getAttribute('max'));
      expect(store.params.has('experience_years_max')).toBe(false);
      await fireEvent.click(screen.getByRole('button', { name: 'Show jobs' }));
      expect(store.params.get('experience_years_max')).toBe(max);
      expect(store.params.get('experience_only_seniority_unspecified')).toBe(withoutLevelOnly);
      expect(store.params.get('experience_include_unspecified')).toBe(includeUnspecified);
    },
  );
});

it('keeps the exact experience stop while adjusting the slider', async () => {
  const store = new FilterStore(new URLSearchParams('experience_years_max=4'));
  render(FilterModal, { store, open: true, onClose() {} });
  await fireEvent.click(screen.getByRole('button', { name: /^Experience/ }));
  const slider = screen.getByRole<HTMLInputElement>('slider', { name: 'Maximum years of experience' });
  const step = slider.valueAsNumber;

  await fireEvent.input(slider, { target: { value: String(step + 1) } });
  expect(slider.getAttribute('aria-valuetext')).toBe('Up to 5 years');
  expect(slider).toHaveProperty('value', String(step + 1));

  await fireEvent.input(slider, { target: { value: String(step + 2) } });
  expect(slider.getAttribute('aria-valuetext')).toBe('Up to 8 years');
  expect(slider).toHaveProperty('value', String(step + 2));
});

describe('Learning & Development specializations', () => {
  it('applies all four roles as one filter and preserves unrelated selections', async () => {
    const store = new FilterStore(
      new URLSearchParams('category=hr,recruiting&category_mode=and&category_exclude=digital_learning'),
    );
    render(FilterModal, { store, open: true, onClose() {} });
    await fireEvent.click(screen.getByRole('button', { name: /^Specialization/ }));
    const allLearning = screen.getByRole('button', { name: 'All Learning & Development' });
    await fireEvent.click(allLearning);
    expect(allLearning.getAttribute('aria-pressed')).toBe('true');
    expect(store.facet('category').include).toEqual(['hr', 'recruiting']);

    await fireEvent.click(allLearning);
    expect(allLearning.getAttribute('aria-pressed')).toBe('false');
    await fireEvent.click(allLearning);
    await fireEvent.click(screen.getByRole('button', { name: 'Show jobs' }));

    expect(store.facet('category')).toEqual({
      include: [
        'hr',
        'recruiting',
        'learning_development',
        'instructional_design',
        'digital_learning',
        'learning_strategy',
      ],
      exclude: [],
      matchAll: false,
    });
  });
});

describe('Hiring again in the Company filter pane', () => {
  it('stages changes, discards a closed draft and applies through the normal action', async () => {
    const store = new FilterStore();
    const view = render(FilterModal, { store, formerEmployersAvailable: true, open: true, onClose() {} });
    await fireEvent.click(screen.getByRole('button', { name: 'Company' }));
    const checkbox = screen.getByRole('checkbox', { name: 'Hiring again' }) as HTMLInputElement;
    await fireEvent.click(checkbox);
    expect(checkbox.checked).toBe(true);
    expect(store.value.formerEmployers).toBe(false);
    expect(screen.getByRole('button', { name: /Company.*1 selected/ })).toBeTruthy();

    await view.rerender({ open: false });
    await view.rerender({ open: true });
    await waitFor(() =>
      expect((screen.getByRole('checkbox', { name: 'Hiring again' }) as HTMLInputElement).checked).toBe(false),
    );
    await fireEvent.click(screen.getByRole('checkbox', { name: 'Hiring again' }));
    await fireEvent.click(screen.getByRole('button', { name: 'Show jobs' }));
    expect(store.value.formerEmployers).toBe(true);
    expect(store.params.get('former_employers')).toBe('true');
  });

  it('shows no facet counts while Hiring again is staged', async () => {
    const facetCounts = { total: 48000, facets: { company_type: { startup: 900 } }, stats: {} };
    const stagedCounts = vi.fn(() => Promise.resolve(facetCounts));
    const previewCount = vi.fn(() => Promise.resolve(37));
    render(FilterModal, {
      store: new FilterStore(),
      formerEmployersAvailable: true,
      open: true,
      onClose() {},
      counts: facetCounts,
      stagedCounts,
      previewCount,
    });

    // Control: the mock reaches the UI, so the absence checks below are not vacuous.
    await fireEvent.click(screen.getByRole('button', { name: /Industry/ }));
    await waitFor(() => expect(screen.getByText('900')).toBeTruthy());
    await waitFor(() => expect(screen.getByRole('button', { name: 'Show 48,000 jobs' })).toBeTruthy());

    await fireEvent.click(screen.getByRole('button', { name: 'Company' }));
    await fireEvent.click(screen.getByRole('checkbox', { name: 'Hiring again' }));
    stagedCounts.mockClear();

    await waitFor(() => expect(screen.getByRole('button', { name: 'Show 37 jobs' })).toBeTruthy(), {
      timeout: 1500,
    });
    expect(stagedCounts).not.toHaveBeenCalled();
    expect(screen.queryByRole('button', { name: 'Show 48,000 jobs' })).toBeNull();

    await fireEvent.click(screen.getByRole('button', { name: /Industry/ }));
    expect(screen.queryByText('900')).toBeNull();
  });

  it.each([
    { signedIn: false, standalone: true },
    { signedIn: true, standalone: false },
  ])('keeps the personal filter unavailable for $signedIn/$standalone', async ({ signedIn, standalone }) => {
    session.set('id', signedIn ? 7 : null);
    render(FilterModal, { store: new FilterStore(), formerEmployersAvailable: standalone, open: true, onClose() {} });
    await fireEvent.click(screen.getByRole('button', { name: 'Company' }));
    expect(screen.queryByRole('checkbox', { name: 'Hiring again' })).toBeNull();
  });

  it('can find and select it through the normal filter search', async () => {
    const store = new FilterStore();
    render(FilterModal, { store, formerEmployersAvailable: true, open: true, onClose() {} });
    await fireEvent.input(screen.getByRole('textbox', { name: 'Search filters' }), {
      target: { value: 'former employers' },
    });
    await fireEvent.click(screen.getByRole('button', { name: 'Hiring again' }));
    expect(store.value.formerEmployers).toBe(false);
    await fireEvent.click(screen.getByRole('button', { name: 'Show jobs' }));
    expect(store.value.formerEmployers).toBe(true);
  });
});

describe('Your watchlist in the Company filter pane', () => {
  it('stages the toggle and applies it through the normal action', async () => {
    const store = new FilterStore();
    render(FilterModal, { store, watchlistAvailable: true, open: true, onClose() {} });
    await fireEvent.click(screen.getByRole('button', { name: 'Company' }));
    const checkbox = screen.getByRole('checkbox', { name: 'Your watchlist' }) as HTMLInputElement;
    await fireEvent.click(checkbox);
    expect(checkbox.checked).toBe(true);
    expect(store.value.watchlist).toBe(false);
    expect(screen.getByRole('button', { name: /Company.*1 selected/ })).toBeTruthy();

    await fireEvent.click(screen.getByRole('button', { name: 'Show jobs' }));
    expect(store.value.watchlist).toBe(true);
    expect(store.params.get('watchlist')).toBe('true');
  });

  it.each([
    { signedIn: false, standalone: true },
    { signedIn: true, standalone: false },
  ])('is unavailable for $signedIn/$standalone', async ({ signedIn, standalone }) => {
    session.set('id', signedIn ? 7 : null);
    render(FilterModal, { store: new FilterStore(), watchlistAvailable: standalone, open: true, onClose() {} });
    await fireEvent.click(screen.getByRole('button', { name: 'Company' }));
    expect(screen.queryByRole('checkbox', { name: 'Your watchlist' })).toBeNull();
  });

  it('can be found and selected through the normal filter search', async () => {
    const store = new FilterStore();
    render(FilterModal, { store, watchlistAvailable: true, open: true, onClose() {} });
    await fireEvent.input(screen.getByRole('textbox', { name: 'Search filters' }), { target: { value: 'watchlist' } });
    await fireEvent.click(screen.getByRole('button', { name: 'Your watchlist' }));
    await fireEvent.click(screen.getByRole('button', { name: 'Show jobs' }));
    expect(store.value.watchlist).toBe(true);
  });
});
