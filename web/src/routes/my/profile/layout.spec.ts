import { render, screen } from '@testing-library/svelte';
import { createRawSnippet, tick } from 'svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import ProfileLayout from './+layout.svelte';

// The contact editors (CV summary, contacts, education) fill their boxes from the résumé
// store. A section rendered before it has loaded would show saved answers as missing — so the
// layout must not open its gate until then.

const { profileStore, resumeStore, screeningStore, auth } = vi.hoisted(() => ({
  auth: { user: { id: 1, tier: 'free' } as { id: number; tier?: string } | null, reread: () => {} },
  profileStore: {
    loaded: true,
    profile: { skills: [] } as unknown,
    ensureLoaded: vi.fn(),
    createIfMissing: vi.fn(),
    refresh: vi.fn(),
  },
  resumeStore: { meta: null, present: false, loaded: false, ensureLoaded: vi.fn(), refresh: vi.fn() },
  screeningStore: { loaded: false, ensureLoaded: vi.fn(), refresh: vi.fn() },
}));

vi.mock('$app/state', () => ({ page: { data: {}, url: new URL('http://localhost/my/profile') } }));
vi.mock('$app/paths', () => ({ resolve: (path: string) => path }));
vi.mock('#lib/auth.svelte.js', async () => {
  const { createSubscriber } = await import('svelte/reactivity');
  const follow = createSubscriber((update) => {
    auth.reread = update;
  });
  const currentUser = () => {
    follow();
    return auth.user;
  };
  return { currentUser, isAuthenticated: () => currentUser() !== null };
});
vi.mock('#lib/profile.svelte.js', () => ({ profileStore }));
vi.mock('#lib/resume.svelte.js', () => ({ resumeStore }));
vi.mock('#lib/screening.svelte.js', () => ({ screeningStore }));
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

/** What the server answers with once it has made the profile. */
function createProfile() {
  profileStore.profile = { skills: [], specializations: [] };
}

beforeEach(() => {
  auth.user = { id: 1, tier: 'free' };
  profileStore.loaded = true;
  profileStore.profile = { skills: [] };
  profileStore.createIfMissing.mockReset().mockImplementation(async () => createProfile());
  profileStore.ensureLoaded.mockReset().mockResolvedValue(undefined);
  resumeStore.ensureLoaded.mockReset();
  resumeStore.loaded = false;
  for (const store of [profileStore, resumeStore, screeningStore]) store.refresh.mockReset();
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
    profileStore.createIfMissing.mockReturnValue(save.promise.then(createProfile));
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

  it('keeps the open section when the session is read again, and opens it anew for another account', async () => {
    resumeStore.loaded = true;
    resumeStore.ensureLoaded.mockResolvedValue(undefined);
    render(ProfileLayout, { props: { children } });
    await settle();
    const section = screen.getByText('section content');
    const signedInAs = async (id: number) => {
      auth.user = { id, tier: 'free' };
      auth.reread();
      await settle();
      return screen.getByText('section content');
    };
    expect(await signedInAs(1)).toBe(section);
    expect(await signedInAs(2)).not.toBe(section);
  });
});

describe('answers saved in another tab', () => {
  const reads = () => [profileStore, resumeStore, screeningStore].map((store) => store.refresh.mock.calls.length);

  afterEach(() => vi.restoreAllMocks());

  /** A store this tab has not read yet, as a first visit finds it. */
  function unread(store: { loaded: boolean; ensureLoaded: typeof resumeStore.ensureLoaded }) {
    store.loaded = false;
    store.ensureLoaded.mockImplementation(async () => {
      store.loaded = true;
    });
  }

  it('re-reads what this tab held from before the visit, and only that', async () => {
    // The feed reads the profile; the résumé is read here first.
    unread(resumeStore);
    render(ProfileLayout, { props: { children } });
    await settle();
    expect(screen.getByText('section content')).toBeTruthy();
    expect(reads()).toEqual([1, 0, 0]);
  });

  it('re-reads everything when the reader comes back to the tab', async () => {
    unread(profileStore);
    unread(resumeStore);
    render(ProfileLayout, { props: { children } });
    await settle();
    expect(reads()).toEqual([0, 0, 0]);

    const visibility = vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('hidden');
    document.dispatchEvent(new Event('visibilitychange'));
    expect(reads()).toEqual([0, 0, 0]);
    visibility.mockReturnValue('visible');
    document.dispatchEvent(new Event('visibilitychange'));
    expect(reads()).toEqual([1, 1, 1]);
  });

  it.each([
    { meanwhile: 'someone with no profile has signed in', loaded: true, created: 1 },
    { meanwhile: 'the session has ended', loaded: false, created: 0 },
  ])('makes a profile only for an account: $meanwhile', async ({ loaded, created }) => {
    unread(resumeStore);
    render(ProfileLayout, { props: { children } });
    await settle();
    profileStore.refresh.mockImplementationOnce(async () => Object.assign(profileStore, { loaded, profile: null }));
    profileStore.ensureLoaded.mockClear();
    document.dispatchEvent(new Event('visibilitychange'));
    await settle();
    expect(profileStore.ensureLoaded).toHaveBeenCalledTimes(created);
    expect(profileStore.createIfMissing).toHaveBeenCalledTimes(created);
    expect(screen.getByText('section content')).toBeTruthy();
  });

  it('leaves a section that has not opened to its own load', async () => {
    resumeStore.ensureLoaded.mockReturnValue(deferred().promise);
    render(ProfileLayout, { props: { children } });
    await settle();
    document.dispatchEvent(new Event('visibilitychange'));
    expect(reads()).toEqual([0, 0, 0]);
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
    auth.user = { id: 1, tier: 'ultra' };
    await open();
    const link = screen.getByRole('link', { name: /ultra plan/i });
    expect(link.getAttribute('href')).toBe('/my/plan');
    expect(screen.queryByText('Free')).toBeNull();
  });

  it('does not label a signed-out or tier-less identity as Free', async () => {
    auth.user = null;
    await open();
    expect(screen.queryByRole('link', { name: /plan/i })).toBeNull();
    auth.user = { id: 1 };
    await open();
    expect(screen.queryByRole('link', { name: /plan/i })).toBeNull();
  });
});
