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
  it('makes the profile alert follow the profile the parse filled', async () => {
    profileStore.refresh.mockImplementation(async () => {
      profileStore.profile = { specializations: ['finance'] };
    });

    await handleCvUploaded();

    expect(syncProfileAlert).toHaveBeenCalledOnce();
  });

  it('leaves the alert alone when the profile could not be read again', async () => {
    await handleCvUploaded();

    expect(profileStore.refresh).toHaveBeenCalledOnce();
    expect(syncProfileAlert).not.toHaveBeenCalled();
  });
});
