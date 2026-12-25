import { render, screen } from '@testing-library/svelte';
import { createRawSnippet, tick } from 'svelte';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import ProfileLayout from './+layout.svelte';

// The contact editors (CV summary, contacts, education) each PUT the WHOLE contact block,
// built from the résumé store's copy. A section rendered before that copy arrives would
// save a partial block over the stored one, wiping every field it did not carry — so the
// layout must not open its gate until the résumé has loaded.

const { profileStore, resumeStore, auth } = vi.hoisted(() => ({
  auth: { user: { tier: 'free' } as { tier?: string } | null },
  profileStore: { loaded: true, profile: { skills: [] } as unknown, ensureLoaded: vi.fn(), createIfMissing: vi.fn() },
  resumeStore: { meta: null, present: false, loaded: false, ensureLoaded: vi.fn() },
}));

vi.mock('$app/state', () => ({ page: { data: {}, url: new URL('http://localhost/my/profile') } }));
vi.mock('$app/paths', () => ({ resolve: (path: string) => path }));
vi.mock('#lib/auth.svelte.js', () => ({
  isAuthenticated: () => auth.user !== null,
  currentUser: () => auth.user,
}));
vi.mock('#lib/profile.svelte.js', () => ({ profileStore }));
vi.mock('#lib/resume.svelte.js', () => ({ resumeStore }));
vi.mock('#lib/screening.svelte.js', () => ({ screeningStore: { ensureLoaded: vi.fn() } }));
vi.mock('#lib/experienceBank.svelte.js', () => ({
  experienceBankStore: { ensureLoaded: vi.fn() },
}));
vi.mock('#lib/profileCompleteness.svelte.js', () => ({ profileCompleteness: () => null }));
vi.mock('#lib/components/AccountSetupCard.svelte', () => ({ default: () => {} }));

const children = createRawSnippet(() => ({ render: () => '<p>section content</p>' }));

function deferred() {
  let resolve!: () => void;
  const promise = new Promise<void>((r) => (resolve = r));
  return { promise, resolve };
}

async function settle() {
  for (let i = 0; i < 5; i++) await tick();
}

beforeEach(() => {
  auth.user = { tier: 'free' };
  profileStore.loaded = true;
  profileStore.profile = { skills: [] };
  profileStore.createIfMissing.mockReset().mockResolvedValue({ skills: [], specializations: [] });
  profileStore.ensureLoaded.mockReset().mockResolvedValue(undefined);
  resumeStore.ensureLoaded.mockReset();
  resumeStore.loaded = false;
});

describe('profile layout gate', () => {
  it('does not overwrite a profile when its initial read failed', async () => {
    profileStore.profile = null;
    profileStore.loaded = false;
    resumeStore.loaded = true;
    resumeStore.ensureLoaded.mockResolvedValue(undefined);
    render(ProfileLayout, { props: { children } });
    await settle();
    expect(profileStore.createIfMissing).not.toHaveBeenCalled();
    expect(screen.getByText("Couldn't load your profile.")).toBeTruthy();
  });

  it('initializes an empty profile before exposing autosaving fields', async () => {
    profileStore.profile = null;
    resumeStore.loaded = true;
    resumeStore.ensureLoaded.mockResolvedValue(undefined);
    const save = deferred();
    profileStore.createIfMissing.mockReturnValue(save.promise);
    render(ProfileLayout, { props: { children } });
    await settle();
    expect(profileStore.createIfMissing).toHaveBeenCalledOnce();
    expect(screen.queryByText('section content')).toBeNull();
    save.resolve();
    await settle();
    expect(screen.getByText('section content')).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'Create profile' })).toBeNull();
  });

  it('shows recovery when initializing the profile fails', async () => {
    profileStore.profile = null;
    resumeStore.loaded = true;
    resumeStore.ensureLoaded.mockResolvedValue(undefined);
    profileStore.createIfMissing.mockRejectedValue(new Error('offline'));
    render(ProfileLayout, { props: { children } });
    await settle();
    expect(screen.getByText("Couldn't load your profile.")).toBeTruthy();
    expect(screen.queryByText('section content')).toBeNull();
  });

  it('keeps the sections hidden until the résumé has loaded', async () => {
    const resume = deferred();
    resumeStore.ensureLoaded.mockReturnValue(resume.promise);
    render(ProfileLayout, { props: { children } });
    await settle();
    expect(screen.queryByText('section content')).toBeNull();

    resumeStore.loaded = true;
    resume.resolve();
    await settle();
    expect(screen.getByText('section content')).toBeTruthy();
  });

  it('shows the load error rather than the sections when the résumé fails to load', async () => {
    // ensureLoaded swallows the failure and leaves `loaded` false.
    resumeStore.ensureLoaded.mockResolvedValue(undefined);
    render(ProfileLayout, { props: { children } });
    await settle();
    expect(screen.queryByText('section content')).toBeNull();
    expect(screen.getByText("Couldn't load your profile.")).toBeTruthy();
  });
});

describe('profile layout plan badge', () => {
  async function open() {
    resumeStore.loaded = true;
    resumeStore.ensureLoaded.mockResolvedValue(undefined);
    render(ProfileLayout, { props: { children } });
    await settle();
  }

  it('links a known Free account to the pricing page, even while the profile loads', async () => {
    render(ProfileLayout, { props: { children } });
    expect(screen.getByRole('link', { name: /free plan/i }).getAttribute('href')).toBe('/pricing');
    await settle();
    expect(screen.getAllByRole('link', { name: /free plan/i })).toHaveLength(1);
  });

  it('shows the real paid tier and links it to the account plan', async () => {
    auth.user = { tier: 'ultra' };
    await open();
    const link = screen.getByRole('link', { name: /ultra plan/i });
    expect(link.getAttribute('href')).toBe('/my/plan');
    expect(screen.queryByText('Free')).toBeNull();
  });

  it('does not label a signed-out or tier-less identity as Free', async () => {
    auth.user = null;
    await open();
    expect(screen.queryByRole('link', { name: /plan/i })).toBeNull();
    auth.user = {};
    await open();
    expect(screen.queryByRole('link', { name: /plan/i })).toBeNull();
  });
});
