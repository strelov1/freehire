import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { LocationPreferences, UserProfile } from '#lib/types.js';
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

// What the server holds: a read answers with it, a save replaces it.
let stored: UserProfile | null;
/** Another tab, a CV upload or the assistant saved while this tab was not looking. */
function savedElsewhere(change: Partial<UserProfile>) {
  stored = { ...(stored ?? emptyProfile), ...change };
}

beforeEach(async () => {
  stored = null;
  profileStore.reset();
  extractResumeProfile.mockReset();
  getProfile.mockReset().mockImplementation(async () => stored);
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
      ) => {
        savedElsewhere({
          specializations,
          skills,
          seniorities,
          excluded_skills,
          excluded_sources,
          location_preferences,
          job_languages,
        });
        return stored;
      },
    );
  putProfileTitles.mockReset().mockImplementation(async (titles) => {
    savedElsewhere({ titles });
    return stored;
  });
  await profileStore.save(['backend'], ['go'], [], null);
  saveProfile.mockClear();
  getProfile.mockClear();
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
    const edit = profileStore.setSpecialization('devops', true);
    await vi.waitFor(() => expect(saveProfile).toHaveBeenCalledOnce());

    const importing = profileStore.mergeResumeExtraction(['rust'], ['frontend']);
    stored = { ...emptyProfile, specializations: ['backend', 'devops'], skills: ['go'] };
    finish(stored);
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
    const edit = profileStore.updateLocation(() => null);
    await Promise.all([upload, edit]);

    expect(getProfile).toHaveBeenCalledTimes(2);
    expect(profileStore.profile?.skills).toEqual(['go', 'rust']);
  });

  it('does not write when an extraction adds nothing', async () => {
    const result = await profileStore.mergeResumeExtraction(['go'], ['backend']);
    expect(saveProfile).not.toHaveBeenCalled();
    expect(result).toEqual({ addedSkills: 0, addedSpecializations: 0, droppedSpecializations: 0 });
  });

  it('shows a skill the extraction names and another tab has added already', async () => {
    savedElsewhere({ skills: ['go', 'rust'] });
    const result = await profileStore.mergeResumeExtraction(['rust'], []);
    expect(saveProfile).not.toHaveBeenCalled();
    expect(result.addedSkills).toBe(0);
    expect(profileStore.profile?.skills).toEqual(['go', 'rust']);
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
    savedElsewhere({ specializations: roles });

    const result = await profileStore.mergeResumeExtraction(['rust'], ['blockchain']);
    expect(profileStore.profile?.specializations).toEqual(roles);
    expect(profileStore.profile?.skills).toEqual(['go', 'rust']);
    expect(result).toEqual({ addedSkills: 1, addedSpecializations: 0, droppedSpecializations: 1 });
  });
});

describe('re-reading the profile', () => {
  it('says whether its own answer was applied', async () => {
    await expect(profileStore.refresh()).resolves.toBe(true);

    getProfile.mockRejectedValueOnce(new Error('offline'));
    await expect(profileStore.refresh()).resolves.toBe(false);

    const older = profileStore.refresh();
    await expect(profileStore.refresh()).resolves.toBe(true);
    await expect(older).resolves.toBe(false);

    const previousAccount = profileStore.refresh();
    profileStore.reset();
    await expect(previousAccount).resolves.toBe(false);
  });
});

describe('profile job language saves', () => {
  it('preserves languages while skills, roles and location change', async () => {
    await profileStore.setJobLanguage('en', true);
    await profileStore.setJobLanguage('ru', true);
    await profileStore.addSkill('rust');
    await profileStore.setSpecialization('devops', true);
    await profileStore.updateLocation(() => null);
    expect(profileStore.profile?.job_languages).toEqual(['en', 'ru']);
    expect(profileStore.profile?.skills).toEqual(['go', 'rust']);
    expect(profileStore.profile?.specializations).toEqual(['backend', 'devops']);
  });

  it('clears languages without discarding the rest of the profile', async () => {
    await profileStore.setJobLanguage('en', true);
    await profileStore.setJobLanguage('en', false);
    expect(profileStore.profile?.job_languages).toEqual([]);
    expect(profileStore.profile?.skills).toEqual(['go']);
  });

  it('keeps the saved languages if the update fails', async () => {
    await profileStore.setJobLanguage('en', true);
    saveProfile.mockRejectedValueOnce(new Error('offline'));
    await expect(profileStore.setJobLanguage('ru', true)).rejects.toThrow('offline');
    expect(profileStore.profile?.job_languages).toEqual(['en']);
  });
});

describe('followed titles', () => {
  beforeEach(() => syncProfileAlert.mockClear());

  it('saves through their own endpoint, applies the reply and syncs the alert', async () => {
    await profileStore.setTitle('Product Owner', true);
    expect(putProfileTitles).toHaveBeenCalledWith(['Product Owner']);
    expect(saveProfile).not.toHaveBeenCalled();
    expect(profileStore.profile?.titles).toEqual(['Product Owner']);
    expect(syncProfileAlert).toHaveBeenCalledOnce();
  });

  it('keeps a saved list over a refresh asked before the save', async () => {
    let answerRead!: (p: UserProfile) => void;
    getProfile.mockReturnValueOnce(new Promise<UserProfile>((resolve) => (answerRead = resolve)));
    const refreshing = profileStore.refresh();
    await profileStore.setTitle('Product Owner', true);
    answerRead({ ...emptyProfile, titles: [] });
    await refreshing;
    expect(profileStore.profile?.titles).toEqual(['Product Owner']);
  });

  it('leaves the profile and the alert alone when the save is refused', async () => {
    putProfileTitles.mockRejectedValue(new Error('too many titles'));
    const before = profileStore.profile;
    await expect(profileStore.setTitle('A sixth title', true)).rejects.toThrow('too many titles');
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

const from = (country: string): LocationPreferences => ({
  work_modes: [],
  remote: { regions: [], countries: [country] },
  base: { country },
  relocation: { open: false },
});

describe('a profile saved elsewhere since this tab read it', () => {
  it('keeps the other fields when this tab edits one', async () => {
    savedElsewhere({ seniorities: ['lead'], excluded_sources: ['lever'], job_languages: ['en'] });
    await profileStore.addSkill('rust');
    expect(stored).toMatchObject({
      specializations: ['backend'],
      skills: ['go', 'rust'],
      seniorities: ['lead'],
      excluded_sources: ['lever'],
      job_languages: ['en'],
    });
    expect(profileStore.profile).toEqual(stored);
  });

  it('adds to and drops from the saved list, never replaces it', async () => {
    savedElsewhere({
      specializations: ['backend', 'devops'],
      seniorities: ['lead'],
      job_languages: ['en'],
      titles: ['Product Owner'],
    });
    await profileStore.setSpecialization('frontend', true);
    await profileStore.setSeniority('senior', true);
    await profileStore.setJobLanguage('ru', true);
    await profileStore.setTitle('Product Manager', true);
    expect(stored).toMatchObject({
      specializations: ['backend', 'devops', 'frontend'],
      seniorities: ['lead', 'senior'],
      job_languages: ['en', 'ru'],
      titles: ['Product Owner', 'Product Manager'],
    });

    savedElsewhere({ specializations: ['backend', 'devops', 'frontend', 'qa'] });
    await profileStore.setSpecialization('devops', false);
    await profileStore.setSpecialization('backend', true); // already there: stays in its place
    expect(stored?.specializations).toEqual(['backend', 'frontend', 'qa']);
  });

  it('creates an empty profile only when the server has none', async () => {
    savedElsewhere({ seniorities: ['lead'] });
    profileStore.reset();
    await expect(profileStore.createIfMissing()).resolves.toEqual(stored);
    expect(saveProfile).not.toHaveBeenCalled();
    expect(profileStore.profile).toEqual(stored);

    stored = null;
    profileStore.reset();
    await profileStore.createIfMissing();
    expect(saveProfile).toHaveBeenCalledOnce();
    expect(profileStore.profile).toEqual(emptyProfile);
  });

  it('keeps what onboarding does not ask for', async () => {
    savedElsewhere({ excluded_skills: ['php'], excluded_sources: ['lever'], job_languages: ['en'] });
    await profileStore.save(['frontend'], ['svelte'], ['senior'], from('pt'));
    expect(stored).toMatchObject({
      specializations: ['frontend'],
      skills: ['svelte'],
      seniorities: ['senior'],
      location_preferences: from('pt'),
      excluded_skills: ['php'],
      excluded_sources: ['lever'],
      job_languages: ['en'],
    });
  });

  it('saves nothing when the profile cannot be read first', async () => {
    getProfile.mockRejectedValueOnce(new Error('offline'));
    const before = profileStore.profile;
    await expect(profileStore.addSkill('rust')).rejects.toThrow('offline');
    expect(saveProfile).not.toHaveBeenCalled();
    expect(profileStore.profile).toBe(before);
  });

  it('sends nothing when the account signs out while the edit is reading', async () => {
    let answer!: (p: UserProfile | null) => void;
    getProfile.mockReturnValueOnce(new Promise<UserProfile | null>((resolve) => (answer = resolve)));
    const edit = profileStore.addSkill('rust');
    await vi.waitFor(() => expect(getProfile).toHaveBeenCalledOnce());
    profileStore.reset();
    answer(stored);
    await expect(edit).rejects.toThrow('The session changed.');
    expect(saveProfile).not.toHaveBeenCalled();
    expect(profileStore.profile).toBeNull();
  });
});

describe('a location save', () => {
  it('is made from the row as stored, not from the copy held here', async () => {
    savedElsewhere({ skills: ['go', 'sql'], location_preferences: from('fr') });
    const edit = vi.fn(() => from('pt'));
    await profileStore.updateLocation(edit);
    expect(edit).toHaveBeenCalledWith(from('fr'));
    expect(stored).toMatchObject({ skills: ['go', 'sql'], location_preferences: from('pt') });
  });
});
