import { fireEvent, render, screen } from '@testing-library/svelte';
import { tick } from 'svelte';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import Page from './+page@my.svelte';

// /roast sends a fresh sign-up straight here, before they have a profile. The page used to
// wait for a profile to exist before loading anything, so that reader sat on the loading
// skeleton forever. It must load the report once the profile read settles, profile or not.

const { profileStore, api, draft } = vi.hoisted(() => ({
  profileStore: { profile: null as unknown, ensureLoaded: vi.fn(), uploadCv: vi.fn() },
  api: { getATSReport: vi.fn(), facetCounts: vi.fn(), runATSReview: vi.fn() },
  draft: { take: vi.fn() },
}));

vi.mock('$app/env', () => ({ browser: true }));
vi.mock('$app/navigation', () => ({
  replaceState: (url: string, state: object) => history.replaceState(state, '', url),
}));
vi.mock('$app/state', () => ({ page: { data: {}, url: new URL('http://localhost/my/profile/cv-readiness') } }));
vi.mock('$app/paths', () => ({ resolve: (path: string) => path }));
vi.mock('#lib/profile.svelte.js', () => ({ profileStore, uploadCvIntoProfile: profileStore.uploadCv }));
vi.mock('#lib/api.js', () => ({ api, isPlanRefusal: () => false }));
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
  history.replaceState({}, '', '/my/profile/cv-readiness');
  profileStore.profile = null;
  profileStore.ensureLoaded.mockReset().mockResolvedValue(undefined);
  profileStore.uploadCv.mockReset().mockResolvedValue({ skills: [], categories: [], stored: true });
  draft.take.mockReset().mockResolvedValue(null);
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
    const params = api.getATSReport.mock.calls[0]?.[0];
    expect(params?.getAll('category')).toEqual(['backend']);
    expect(location.search).toContain('category=backend');
  });

  it('keeps a role selected in the browser URL', async () => {
    history.replaceState({}, '', '/my/profile/cv-readiness?category=frontend');
    profileStore.profile = { specializations: ['backend'], skills: [] };
    render(Page);
    await settle();
    expect(api.getATSReport.mock.calls[0]?.[0]?.getAll('category')).toEqual(['frontend']);
  });

  it('only stores the checked CV after the reader confirms', async () => {
    draft.take.mockResolvedValue({ cv: 'My CV text', fileName: '', savedAt: Date.now() - 60_000 });
    render(Page);
    await settle();
    expect(profileStore.uploadCv).not.toHaveBeenCalled();
    expect(api.getATSReport).toHaveBeenCalled();

    api.getATSReport.mockClear();
    await fireEvent.click(screen.getByRole('button', { name: 'Save CV' }));
    await settle();
    expect(profileStore.uploadCv).toHaveBeenCalledWith('My CV text');
    expect(api.getATSReport).toHaveBeenCalled();
  });

  it('keeps the offer for retry when extraction did not store the CV', async () => {
    draft.take.mockResolvedValue({ cv: 'My CV text', fileName: '', savedAt: Date.now() });
    profileStore.uploadCv.mockResolvedValueOnce({ stored: false });
    render(Page);
    await settle();
    await fireEvent.click(screen.getByRole('button', { name: 'Save CV' }));
    await settle();
    expect(screen.getByRole('button', { name: 'Save CV' })).toBeTruthy();
  });
});
