import { fireEvent, render, screen } from '@testing-library/svelte';
import { tick } from 'svelte';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import Page from './+page@my.svelte';

// /roast sends a fresh sign-up straight here, before they have a profile. The page used to
// wait for a profile to exist before loading anything, so that reader sat on the loading
// skeleton forever. It must load the report once the profile read settles, profile or not.

const { profileStore, api, draft, user } = vi.hoisted(() => ({
  profileStore: { profile: null as unknown, ensureLoaded: vi.fn(), refresh: vi.fn() },
  api: { getATSReport: vi.fn(), facetCounts: vi.fn(), runATSReview: vi.fn(), extractResumeProfile: vi.fn() },
  draft: { take: vi.fn() },
  user: { created_at: null as string | null },
}));

vi.mock('$app/state', () => ({ page: { data: {}, url: new URL('http://localhost/my/profile/cv-readiness') } }));
vi.mock('$app/paths', () => ({ resolve: (path: string) => path }));
vi.mock('#lib/profile.svelte.js', () => ({ profileStore }));
vi.mock('#lib/api.js', () => ({ api, isPlanRefusal: () => false }));
vi.mock('#lib/auth.svelte.js', () => ({ currentUser: () => user }));
vi.mock('#lib/roastDraft.js', async (importOriginal) => ({
  ...(await importOriginal<typeof import('#lib/roastDraft.js')>()),
  roastDraft: draft,
}));
vi.mock('#lib/components/filters/FilterSummary.svelte', () => ({ default: () => {} }));
vi.mock('#lib/components/filters/FilterModal.svelte', () => ({ default: () => {} }));
vi.mock('#lib/components/FilterEdgeTab.svelte', () => ({ default: () => {} }));

async function settle() {
  for (let i = 0; i < 10; i++) await tick();
}

beforeEach(() => {
  profileStore.profile = null;
  profileStore.ensureLoaded.mockReset().mockResolvedValue(undefined);
  profileStore.refresh.mockReset().mockResolvedValue(undefined);
  api.extractResumeProfile.mockReset().mockResolvedValue({ skills: [], categories: [] });
  draft.take.mockReset().mockResolvedValue(null);
  user.created_at = new Date(Date.now() - 365 * 24 * 3600 * 1000).toISOString();
  api.getATSReport.mockReset().mockResolvedValue({ has_cv: false, report: null });
  api.facetCounts.mockReset().mockResolvedValue({ total: 0 });
});

describe('cv-readiness page', () => {
  it('loads the report for a reader with no profile yet', async () => {
    render(Page);
    await settle();
    expect(profileStore.ensureLoaded).toHaveBeenCalled();
    expect(api.getATSReport).toHaveBeenCalled();
    expect(screen.getByText('Add your CV to score its ATS readiness')).toBeTruthy();
  });

  it('seeds the comparison role from the profile when there is one', async () => {
    profileStore.profile = { specializations: ['backend'], skills: [] };
    render(Page);
    await settle();
    const params = api.getATSReport.mock.calls[0]?.[0] as URLSearchParams;
    expect(params.getAll('category')).toEqual(['backend']);
  });

  it('stores the CV checked on /roast in the account that sign-up just created', async () => {
    const savedAt = Date.now() - 60_000;
    user.created_at = new Date(savedAt + 10_000).toISOString();
    draft.take.mockResolvedValue({ cv: 'My CV text', fileName: '', savedAt });
    render(Page);
    await settle();
    expect(api.extractResumeProfile).toHaveBeenCalledWith('My CV text');
    expect(profileStore.refresh).toHaveBeenCalled();
    // The report loads after the CV is stored, so it reads the stored CV.
    expect(api.extractResumeProfile.mock.invocationCallOrder[0]).toBeLessThan(
      api.getATSReport.mock.invocationCallOrder[0] ?? Infinity,
    );
  });

  it('only offers the checked CV to an account that existed before', async () => {
    draft.take.mockResolvedValue({ cv: 'My CV text', fileName: '', savedAt: Date.now() - 60_000 });
    render(Page);
    await settle();
    expect(api.extractResumeProfile).not.toHaveBeenCalled();
    await fireEvent.click(screen.getByRole('button', { name: 'Save CV' }));
    await settle();
    expect(api.extractResumeProfile).toHaveBeenCalledWith('My CV text');
  });
});
