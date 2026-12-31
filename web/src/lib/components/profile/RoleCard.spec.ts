import { cleanup, fireEvent, render, screen } from '@testing-library/svelte';
import { tick } from 'svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { UserProfile } from '#lib/types.js';
import { FACET_ALIASES } from '#lib/generated/contracts.js';
import { CATEGORY_OPTIONS, SENIORITY_OPTIONS } from '#lib/facets.js';
import { format } from '#lib/i18n/t.js';
import { MAX_SPECIALIZATIONS } from '#lib/profileLimits.js';
import { messages } from '../ProfileForm.messages';
import RoleCard from './RoleCard.svelte';

vi.mock('$app/state', () => ({ page: { data: { locale: 'en' } } }));
const mock = vi.hoisted(() => ({
  setSeniority: vi.fn(),
  setSpecialization: vi.fn(),
  setTitle: vi.fn(),
}));
vi.mock('#lib/profile.svelte.js', () => ({ profileStore: mock }));
// What GET /dictionary/title answers for the titles these tests type.
const readings: Record<string, { category?: string; seniority?: string }> = {
  'Senior Product Manager': { category: 'product', seniority: 'senior' },
  'Technical Product Manager': { category: 'product' },
  'Senior Backend Engineer': { category: 'backend', seniority: 'senior' },
  'Senior SOC Analyst': { category: 'security', seniority: 'senior' },
  'Product Lead': { category: 'product' },
};
const apiMock = vi.hoisted(() => ({ readTitle: vi.fn(), suggest: vi.fn() }));
vi.mock('#lib/api.js', () => ({ api: apiMock }));

beforeEach(() => {
  mock.setSeniority.mockReset().mockResolvedValue({});
  mock.setSpecialization.mockReset().mockResolvedValue({});
  mock.setTitle.mockReset().mockResolvedValue({});
  apiMock.readTitle.mockReset().mockImplementation(async (q: string) => readings[q] ?? {});
  apiMock.suggest.mockReset().mockResolvedValue([]);
});
afterEach(cleanup);

const rolesBox = () => screen.getByRole('textbox', { name: messages.en.searchRoles });
const titlesBox = () => screen.getByRole('textbox', { name: messages.en.searchTitles });

const profile: UserProfile = {
  specializations: ['network_engineering', 'it_support'],
  skills: [],
  seniorities: [],
  job_languages: [],
  excluded_skills: [],
  excluded_sources: [],
  excluded_companies: [],
  titles: [],
  location_preferences: null,
  derived_location: null,
  cv: null,
  created_at: null,
  updated_at: null,
};

describe('profile specialization discovery', () => {
  it.each([
    ['SOC Analyst', 'Security'],
    ['Cybersecurity SOC Analyst', 'Security'],
    ['Computer Networking', 'Network Engineering'],
    ['Network Support', 'IT Support / Help Desk'],
    ['Cloud Computing', 'DevOps'],
    [
      'Systems Administrator',
      CATEGORY_OPTIONS.find((o) =>
        Object.entries(FACET_ALIASES).some(
          ([key, aliases]) => key === o.value && aliases.some((alias) => alias === 'systems administrator'),
        ),
      )?.label ?? 'System Administration',
    ],
    ['Cloud Engineer', 'DevOps'],
    ['Helpdesk', 'IT Support / Help Desk'],
  ])('finds the specialization for %s', async (query, label) => {
    render(RoleCard, { profile });
    await fireEvent.input(rolesBox(), { target: { value: query } });
    expect(screen.getByRole('button', { name: label })).toBeTruthy();
  });

  it('links to jobs with all selected specializations', () => {
    render(RoleCard, { profile });
    const href = screen.getByRole('link', { name: 'Find jobs in these specializations' }).getAttribute('href');
    const url = new URL(href ?? '', 'https://freehire.me');
    expect(url.pathname).toBe('/jobs');
    expect(url.searchParams.get('category')).toBe('network_engineering,it_support');
    expect(url.searchParams.has('q')).toBe(false);
  });

  it('does not offer an unfiltered job link when no specialization is selected', () => {
    render(RoleCard, { profile: { ...profile, specializations: [] } });
    expect(screen.queryByRole('link', { name: 'Find jobs in these specializations' })).toBeNull();
  });
});

describe('profile roles from a typed job title', () => {
  const label = (value: string) => CATEGORY_OPTIONS.find((o) => o.value === value)?.label ?? value;
  const type = (query: string) => fireEvent.input(rolesBox(), { target: { value: query } });
  // Until the dictionary's reading is on screen: an option the title itself spells shows sooner.
  const read = async (query: string) => {
    await vi.waitFor(() => expect(apiMock.readTitle).toHaveBeenCalledWith(query, expect.any(AbortSignal)));
    await apiMock.readTitle.mock.results.at(-1)?.value;
    await tick();
  };

  it.each([
    ['Senior Product Manager', 'product'],
    ['Technical Product Manager', 'product'],
    ['Senior Backend Engineer', 'backend'],
    ['Senior SOC Analyst', 'security'],
  ])('offers the specialization the title dictionary files %s under', async (query, value) => {
    render(RoleCard, { profile });
    await type(query);
    await read(query);
    expect(screen.getByRole('button', { name: label(value) })).toBeTruthy();
  });

  it('does not offer an unrelated specialization one typo away from a common title', async () => {
    render(RoleCard, { profile });
    await type('Product Lead');
    await vi.waitFor(() => expect(screen.getByRole('button', { name: label('product') })).toBeTruthy());
    expect(screen.queryByRole('button', { name: label('manufacturing') })).toBeNull();

    await type('CPO');
    await vi.waitFor(() => expect(apiMock.readTitle).toHaveBeenCalledWith('CPO', expect.any(AbortSignal)));
    for (const typo of ['hardware', 'finance', 'operations']) {
      expect(screen.queryByRole('button', { name: label(typo) })).toBeNull();
    }
  });

  it('offers the level the title states, still after the specialization is picked', async () => {
    render(RoleCard, { profile });
    await type('Senior Product Manager');
    const addLevel = format(messages.en.addTitleLevel, { level: 'Senior' });
    await vi.waitFor(() => expect(screen.getByRole('button', { name: addLevel })).toBeTruthy());
    await fireEvent.click(screen.getByRole('button', { name: label('product') }));
    expect(mock.setSpecialization).toHaveBeenCalledWith('product', true);
    await fireEvent.click(screen.getByRole('button', { name: addLevel }));
    expect(mock.setSeniority).toHaveBeenCalledWith('senior', true);
  });

  it("stops offering a picked title's level once a new search starts, however short", async () => {
    render(RoleCard, { profile });
    await type('Senior Product Manager');
    const addLevel = format(messages.en.addTitleLevel, { level: 'Senior' });
    await vi.waitFor(() => expect(screen.getByRole('button', { name: addLevel })).toBeTruthy());
    await fireEvent.click(screen.getByRole('button', { name: label('product') }));
    expect(screen.getByRole('button', { name: addLevel })).toBeTruthy();
    await type('QA');
    expect(screen.queryByRole('button', { name: addLevel })).toBeNull();
  });

  it('offers no level the profile already states', async () => {
    render(RoleCard, { profile: { ...profile, seniorities: ['senior'] } });
    await type('Senior Product Manager');
    await read('Senior Product Manager');
    expect(screen.getByRole('button', { name: label('product') })).toBeTruthy();
    expect(screen.queryByText(messages.en.titleLevel)).toBeNull();
  });
});

describe('profile role autosave guards', () => {
  it('makes no second write while a level save is pending', async () => {
    let finish: (value: unknown) => void = () => {};
    mock.setSeniority.mockReturnValue(new Promise((resolve) => (finish = resolve)));
    render(RoleCard, { profile });
    const label = (value: string) => SENIORITY_OPTIONS.find((o) => o.value === value)?.label ?? value;
    await fireEvent.click(screen.getByRole('button', { name: label('senior') }));
    await fireEvent.click(screen.getByRole('button', { name: label('lead') }));
    expect(mock.setSeniority).toHaveBeenCalledOnce();
    expect(mock.setSeniority).toHaveBeenCalledWith('senior', true);
    finish({});
    await vi.waitFor(() => expect(screen.getByRole('button', { name: label('lead') })).toBeTruthy());
    expect(mock.setSeniority).toHaveBeenCalledOnce();
  });

  it('refuses a specialization past the cap without writing and says why', async () => {
    const full = CATEGORY_OPTIONS.slice(0, MAX_SPECIALIZATIONS);
    const extra = CATEGORY_OPTIONS[MAX_SPECIALIZATIONS];
    if (!extra) throw new Error('need more categories than the specialization cap');
    render(RoleCard, { profile: { ...profile, specializations: full.map((o) => o.value) } });
    await fireEvent.input(rolesBox(), { target: { value: extra.label } });
    await fireEvent.click(screen.getByRole('button', { name: extra.label }));
    expect(mock.setSpecialization).not.toHaveBeenCalled();
    expect(screen.getByText(format(messages.en.rolesLimit, { max: String(MAX_SPECIALIZATIONS) }))).toBeTruthy();
  });
});

describe('profile exact titles', () => {
  const suggestion = (text: string, jobs: number) => ({ text, jobs, parts: [{ kind: 'title', text }] });

  it('follows a suggested title, showing how many jobs it names', async () => {
    apiMock.suggest.mockResolvedValue([
      suggestion('Product Owner', 4330),
      {
        text: 'Product Owner Acme',
        jobs: 3,
        parts: [
          { kind: 'title', text: 'Product Owner' },
          { kind: 'company', slug: 'acme', text: 'Acme' },
        ],
      },
    ]);
    render(RoleCard, { profile });
    await fireEvent.input(titlesBox(), { target: { value: 'product own' } });
    // The count is part of the pill's name, after the label.
    const pick = await screen.findByRole('button', { name: /^Product Owner,\s?4,330$/ });
    expect(screen.queryByRole('button', { name: /Acme/ })).toBeNull();
    await fireEvent.click(pick);
    expect(mock.setTitle).toHaveBeenCalledWith('Product Owner', true);
    expect(apiMock.suggest).toHaveBeenCalledWith('product own', 10, expect.any(AbortSignal));
  });

  it('follows the typed text when no suggestion names it', async () => {
    render(RoleCard, { profile });
    await fireEvent.input(titlesBox(), { target: { value: 'Менеджер по продукту' } });
    await fireEvent.click(screen.getByRole('button', { name: 'Менеджер по продукту' }));
    expect(mock.setTitle).toHaveBeenCalledWith('Менеджер по продукту', true);
  });

  it('drops a saved title and links to jobs with the saved ones', async () => {
    render(RoleCard, { profile: { ...profile, titles: ['Product Owner', 'Product Manager'] } });
    const href = screen.getByRole('link', { name: messages.en.findTitleJobs }).getAttribute('href');
    expect(new URL(href ?? '', 'https://freehire.me').searchParams.get('q')).toBe(
      'title:"Product Owner" OR title:"Product Manager"',
    );
    const saved = screen.getByRole('button', { name: 'Product Owner' });
    expect(saved.getAttribute('aria-pressed')).toBe('true');
    await fireEvent.click(saved);
    expect(mock.setTitle).toHaveBeenCalledWith('Product Owner', false);
  });

  it('refuses a title that makes the list too long once encoded, and says why', async () => {
    const long = (i: number) => `${i} ${'я'.repeat(40)}`;
    render(RoleCard, { profile: { ...profile, titles: [long(0), long(1), long(2)] } });
    await fireEvent.input(titlesBox(), { target: { value: long(3) } });
    await fireEvent.click(screen.getByRole('button', { name: long(3) }));
    expect(mock.setTitle).not.toHaveBeenCalled();
    expect(screen.getByText(messages.en.titlesTooLong)).toBeTruthy();
  });

  it('refuses a title past the cap without writing and says why', async () => {
    render(RoleCard, { profile: { ...profile, titles: ['A1', 'B2', 'C3', 'D4', 'E5'] } });
    await fireEvent.input(titlesBox(), { target: { value: 'Product Owner' } });
    await fireEvent.click(screen.getByRole('button', { name: 'Product Owner' }));
    expect(mock.setTitle).not.toHaveBeenCalled();
    expect(screen.getByText(format(messages.en.titlesLimit, { max: '5' }))).toBeTruthy();
  });
});
