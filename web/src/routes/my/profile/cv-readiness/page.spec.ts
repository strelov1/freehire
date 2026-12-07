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
vi.mock('$app/state', () => ({
  page: {
    data: {},
    get url() {
      return new URL(location.href);
    },
  },
}));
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

const mergedUpload = {
  skills: [],
  categories: ['backend'],
  stored: true,
  profile: { added_skills: 0, added_specializations: 1, dropped_specializations: 0 },
};

async function settle() {
  for (let i = 0; i < 10; i++) await tick();
}

beforeEach(() => {
  history.replaceState({}, '', '/my/profile/cv-readiness');
  profileStore.profile = null;
  profileStore.ensureLoaded.mockReset().mockResolvedValue(undefined);
  profileStore.uploadCv.mockReset().mockResolvedValue(mergedUpload);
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
    profileStore.uploadCv.mockImplementationOnce(async () => {
      profileStore.profile = { specializations: ['backend'], skills: [] };
      return mergedUpload;
    });
    await fireEvent.click(screen.getByRole('button', { name: 'Save CV' }));
    await settle();
    expect(profileStore.uploadCv).toHaveBeenCalledWith('My CV text');
    expect(api.getATSReport.mock.calls[0]?.[0]?.getAll('category')).toEqual(['backend']);
  });

  it('ignores a review response from before the CV was replaced', async () => {
    const report = (overall: number, reviewed = false) => ({
      has_cv: true,
      report: { overall, potential: overall, reviewed },
    });
    const pending = Promise.withResolvers<ReturnType<typeof report>>();
    api.getATSReport.mockResolvedValueOnce(report(40)).mockResolvedValue(report(80));
    api.runATSReview.mockReturnValueOnce(pending.promise);
    draft.take.mockResolvedValue({ cv: 'My CV text', fileName: '', savedAt: Date.now() });
    render(Page);
    await settle();

    await fireEvent.click(screen.getByRole('button', { name: 'Run AI review' }));
    expect(api.runATSReview).toHaveBeenCalledOnce();
    await fireEvent.click(screen.getByRole('button', { name: 'Save CV' }));
    expect(await screen.findByText('80')).toBeTruthy();
    pending.resolve(report(60, true));
    await settle();

    expect(screen.queryByText('60')).toBeNull();
    expect(screen.getByText('80')).toBeTruthy();
  });

  it('keeps the offer when storing the CV fails', async () => {
    draft.take.mockResolvedValue({ cv: 'My CV text', fileName: '', savedAt: Date.now() });
    profileStore.uploadCv.mockResolvedValueOnce({ stored: false });
    render(Page);
    await settle();
    await fireEvent.click(screen.getByRole('button', { name: 'Save CV' }));
    await settle();
    expect(screen.getByRole('button', { name: 'Save CV' })).toBeTruthy();
    expect(api.getATSReport).toHaveBeenCalledOnce();
  });

  it('compares the existing CV against a newly added role when storing the new CV fails', async () => {
    draft.take.mockResolvedValue({ cv: 'My CV text', fileName: '', savedAt: Date.now() });
    profileStore.uploadCv.mockImplementationOnce(async () => {
      profileStore.profile = { specializations: ['backend'], skills: [] };
      return { ...mergedUpload, stored: false };
    });
    render(Page);
    await settle();
    expect(api.getATSReport.mock.calls[0]?.[0]?.getAll('category')).toEqual([]);

    await fireEvent.click(screen.getByRole('button', { name: 'Save CV' }));
    await settle();

    expect(api.getATSReport.mock.lastCall?.[0]?.getAll('category')).toEqual(['backend']);
    expect(screen.getByRole('button', { name: 'Save CV' })).toBeTruthy();
  });

  it('refreshes the stored CV report and keeps the offer when the profile merge fails', async () => {
    api.getATSReport
      .mockResolvedValueOnce({ has_cv: true, report: { overall: 40, potential: 40 } })
      .mockResolvedValueOnce({ has_cv: true, report: { overall: 80, potential: 80 } });
    draft.take.mockResolvedValue({ cv: 'My CV text', fileName: '', savedAt: Date.now() });
    profileStore.uploadCv.mockResolvedValueOnce({ stored: true });
    render(Page);
    expect(await screen.findByText('40')).toBeTruthy();

    await fireEvent.click(screen.getByRole('button', { name: 'Save CV' }));

    expect(await screen.findByText('80')).toBeTruthy();
    expect(screen.queryByText('40')).toBeNull();
    expect(screen.getByText('CV saved. Try again to add its roles and skills to your profile.')).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Save CV' })).toBeTruthy();
  });
});
