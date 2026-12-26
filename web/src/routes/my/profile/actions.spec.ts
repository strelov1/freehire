import { beforeEach, describe, expect, it, vi } from 'vitest';
import { handleCvUploaded } from './actions';

const { profileStore, syncProfileAlert } = vi.hoisted(() => ({
  profileStore: { profile: { specializations: [] as string[] }, refresh: vi.fn() },
  syncProfileAlert: vi.fn(),
}));

vi.mock('#lib/profile.svelte.js', () => ({ profileStore }));
vi.mock('#lib/profileAlertSync.js', () => ({ syncProfileAlert }));
vi.mock('#lib/experienceBank.svelte.js', () => ({ experienceBankStore: { refresh: vi.fn() } }));
vi.mock('#lib/resume.svelte.js', () => ({
  resumeStore: { noteUpload: vi.fn(), waitForParse: vi.fn().mockResolvedValue(true) },
}));

beforeEach(() => {
  profileStore.refresh.mockReset();
  syncProfileAlert.mockReset();
});

describe('handleCvUploaded', () => {
  it('makes the profile alert follow the role the parse filled', async () => {
    profileStore.profile = { specializations: ['finance'] };
    profileStore.refresh.mockResolvedValue(true);

    await handleCvUploaded();

    expect(syncProfileAlert).toHaveBeenCalledOnce();
  });

  it.each([
    ['the read after the parse was not applied', false, ['finance']],
    ['the profile still states no role', true, []],
  ])('leaves the alert alone when %s', async (_, applied, specializations) => {
    profileStore.profile = { specializations };
    profileStore.refresh.mockResolvedValue(applied);

    await handleCvUploaded();

    expect(profileStore.refresh).toHaveBeenCalledOnce();
    expect(syncProfileAlert).not.toHaveBeenCalled();
  });
});
