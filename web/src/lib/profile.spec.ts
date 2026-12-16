import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { UserProfile } from '#lib/types.js';
import { profileStore, uploadCvIntoProfile } from './profile.svelte';

const {
  extractResumeProfile,
  getProfile,
  saveProfile,
  excludeCompany,
  restoreCompany,
  putProfileTitles,
  syncProfileAlert,
} = vi.hoisted(() => ({
  extractResumeProfile: vi.fn(),
  getProfile: vi.fn(),
  saveProfile: vi.fn(),
  excludeCompany: vi.fn(),
  restoreCompany: vi.fn(),
  putProfileTitles: vi.fn(),
  syncProfileAlert: vi.fn().mockResolvedValue(undefined),
}));
vi.mock('#lib/api.js', () => ({
  api: { extractResumeProfile, getProfile, saveProfile, excludeCompany, restoreCompany, putProfileTitles },
}));
vi.mock('#lib/profileAlertSync.js', () => ({ syncProfileAlert }));

const emptyProfile: UserProfile = {
  specializations: [],
  skills: [],
  seniorities: [],
  excluded_skills: [],
  excluded_sources: [],
  excluded_companies: [],
  titles: [],
  job_languages: [],
  location_preferences: null,
  derived_location: null,
  cv: null,
  created_at: null,
  updated_at: null,
};

beforeEach(async () => {
  profileStore.reset();
  extractResumeProfile.mockReset();
  getProfile.mockReset();
  saveProfile
    .mockReset()
    .mockImplementation(
      async (
        specializations,
        skills,
        seniorities,
        excluded_skills,
        excluded_sources,
        location_preferences,
        job_languages,
      ) => ({
        ...emptyProfile,
        specializations,
        skills,
        seniorities,
        excluded_skills,
        excluded_sources,
        location_preferences,
        job_languages,
      }),
    );
  await profileStore.save(['backend'], ['go'], [], [], [], null);
  saveProfile.mockClear();
});

describe('profile CV merge', () => {
  it('preserves a manual role edit queued before the CV import', async () => {
    let finish!: (profile: UserProfile) => void;
    saveProfile.mockImplementationOnce(
      () =>
        new Promise<UserProfile>((resolve) => {
          finish = resolve;
        }),
    );
    const edit = profileStore.updateSpecializations(['backend', 'devops']);
    await vi.waitFor(() => expect(saveProfile).toHaveBeenCalledOnce());

    const importing = profileStore.mergeResumeExtraction(['rust'], ['frontend']);
    finish({ ...emptyProfile, specializations: ['backend', 'devops'], skills: ['go'] });
    await edit;
    const result = await importing;

    expect(profileStore.profile?.specializations).toEqual(['backend', 'devops', 'frontend']);
    expect(profileStore.profile?.skills).toEqual(['go', 'rust']);
    expect(result).toEqual({ addedSkills: 1, addedSpecializations: 1, droppedSpecializations: 0 });
  });

  it('refreshes after a server merge before a queued edit replaces the profile', async () => {
    extractResumeProfile.mockResolvedValue({
      skills: ['rust'],
      categories: [],
      profile: { added_skills: 1, added_specializations: 0, dropped_specializations: 0 },
    });
    getProfile
      .mockRejectedValueOnce(new Error('temporary read failure'))
      .mockResolvedValueOnce({ ...emptyProfile, specializations: ['backend'], skills: ['go', 'rust'] });

    const upload = uploadCvIntoProfile('My CV');
    const edit = profileStore.updateLocation(null);
    await Promise.all([upload, edit]);

    expect(getProfile).toHaveBeenCalledTimes(2);
    expect(profileStore.profile?.skills).toEqual(['go', 'rust']);
  });

  it('does not write when an extraction adds nothing', async () => {
    const result = await profileStore.mergeResumeExtraction(['go'], ['backend']);
    expect(saveProfile).not.toHaveBeenCalled();
    expect(result).toEqual({ addedSkills: 0, addedSpecializations: 0, droppedSpecializations: 0 });
  });

  it('caps imported roles while preserving every manually selected role', async () => {
    const roles = [
      'backend',
      'frontend',
      'fullstack',
      'mobile',
      'devops',
      'sre',
      'qa',
      'security',
      'hardware',
      'embedded',
    ];
    await profileStore.updateSpecializations(roles);
    saveProfile.mockClear();

    const result = await profileStore.mergeResumeExtraction(['rust'], ['blockchain']);
    expect(profileStore.profile?.specializations).toEqual(roles);
    expect(profileStore.profile?.skills).toEqual(['go', 'rust']);
    expect(result).toEqual({ addedSkills: 1, addedSpecializations: 0, droppedSpecializations: 1 });
  });
});

describe('profile job language saves', () => {
  it('preserves languages while skills, roles and location change', async () => {
    await profileStore.updateJobLanguages(['en', 'ru']);
    await profileStore.addSkill('rust');
    await profileStore.updateSpecializations(['devops']);
    await profileStore.updateLocation(null);
    expect(profileStore.profile?.job_languages).toEqual(['en', 'ru']);
    expect(profileStore.profile?.skills).toEqual(['go', 'rust']);
    expect(profileStore.profile?.specializations).toEqual(['devops']);
  });

  it('clears languages without discarding the rest of the profile', async () => {
    await profileStore.updateJobLanguages(['en']);
    await profileStore.updateJobLanguages([]);
    expect(profileStore.profile?.job_languages).toEqual([]);
    expect(profileStore.profile?.skills).toEqual(['go']);
  });

  it('keeps the saved languages if the update fails', async () => {
    await profileStore.updateJobLanguages(['en']);
    saveProfile.mockRejectedValueOnce(new Error('offline'));
    await expect(profileStore.updateJobLanguages(['ru'])).rejects.toThrow('offline');
    expect(profileStore.profile?.job_languages).toEqual(['en']);
  });
});

describe('followed titles', () => {
  beforeEach(() => {
    putProfileTitles.mockReset();
    syncProfileAlert.mockClear();
  });

  it('saves through their own endpoint, applies the reply and syncs the alert', async () => {
    putProfileTitles.mockResolvedValue({ ...emptyProfile, titles: ['Product Owner'] });
    await profileStore.updateTitles(['Product Owner']);
    expect(putProfileTitles).toHaveBeenCalledWith(['Product Owner']);
    expect(saveProfile).not.toHaveBeenCalled();
    expect(profileStore.profile?.titles).toEqual(['Product Owner']);
    expect(syncProfileAlert).toHaveBeenCalledOnce();
  });

  it('keeps a saved list over a refresh asked before the save', async () => {
    let answerRead!: (p: UserProfile) => void;
    getProfile.mockReturnValue(new Promise<UserProfile>((resolve) => (answerRead = resolve)));
    const refreshing = profileStore.refresh();
    putProfileTitles.mockResolvedValue({ ...emptyProfile, titles: ['Product Owner'] });
    await profileStore.updateTitles(['Product Owner']);
    answerRead({ ...emptyProfile, titles: [] });
    await refreshing;
    expect(profileStore.profile?.titles).toEqual(['Product Owner']);
  });

  it('leaves the profile and the alert alone when the save is refused', async () => {
    putProfileTitles.mockRejectedValue(new Error('too many titles'));
    const before = profileStore.profile;
    await expect(profileStore.updateTitles(['A', 'B', 'C', 'D', 'E', 'F'])).rejects.toThrow('too many titles');
    expect(profileStore.profile).toBe(before);
    expect(syncProfileAlert).not.toHaveBeenCalled();
  });
});

describe('companies to avoid', () => {
  beforeEach(() => {
    excludeCompany.mockReset();
    restoreCompany.mockReset();
    syncProfileAlert.mockClear();
  });

  it('hides through its own endpoint, applies the reply and syncs the alert', async () => {
    excludeCompany.mockResolvedValue({ ...emptyProfile, skills: ['go'], excluded_companies: ['acme'] });
    await profileStore.avoidCompany('acme');
    expect(excludeCompany).toHaveBeenCalledWith('acme');
    expect(saveProfile).not.toHaveBeenCalled();
    expect(profileStore.profile?.excluded_companies).toEqual(['acme']);
    expect(syncProfileAlert).toHaveBeenCalledOnce();
  });

  it('leaves the profile and the alert alone when the list is full (409)', async () => {
    excludeCompany.mockRejectedValue(new Error('full'));
    const before = profileStore.profile;
    await expect(profileStore.avoidCompany('acme')).rejects.toThrow('full');
    expect(profileStore.profile).toBe(before);
    expect(syncProfileAlert).not.toHaveBeenCalled();
  });

  it('restores through its own endpoint and keeps the reply', async () => {
    restoreCompany.mockResolvedValue({ ...emptyProfile, skills: ['go'], excluded_companies: [] });
    await profileStore.unavoidCompany('acme');
    expect(restoreCompany).toHaveBeenCalledWith('acme');
    expect(profileStore.profile?.excluded_companies).toEqual([]);
    expect(syncProfileAlert).toHaveBeenCalledOnce();
  });

  it('drops old-session replies and queued exclusions after sign-out', async () => {
    let finish!: (p: UserProfile) => void;
    excludeCompany.mockReturnValue(new Promise<UserProfile>((resolve) => (finish = resolve)));
    const hiding = profileStore.avoidCompany('acme');
    await vi.waitFor(() => expect(excludeCompany).toHaveBeenCalled());
    const queued = expect(profileStore.avoidCompany('other')).rejects.toThrow('The session changed.');
    profileStore.reset();
    finish({ ...emptyProfile, excluded_companies: ['acme'] });
    await hiding;
    await queued;
    expect(excludeCompany).toHaveBeenCalledOnce();
    expect(syncProfileAlert).not.toHaveBeenCalled();
    expect(profileStore.profile).toBeNull();
  });
});
