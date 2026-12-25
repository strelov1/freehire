import { beforeEach, describe, expect, it, vi } from 'vitest';
import { ApiError } from '#lib/api-core.js';

const dismissJob = vi.fn();
const saveJob = vi.fn();
vi.mock('#lib/api.js', () => ({
  api: { dismissJob: (s: string) => dismissJob(s), saveJob: (s: string) => saveJob(s) },
}));
let userID = 'u1';
vi.mock('#lib/auth.svelte.js', () => ({ isAuthenticated: () => true, currentUser: () => ({ id: userID }) }));
vi.mock('#lib/signin.js', () => ({ promptSignIn: vi.fn() }));
const ensureDismissedLoaded = vi.fn();
const markDismissed = vi.fn();
const markUndismissed = vi.fn();
vi.mock('#lib/dismissedJobs.svelte.js', () => ({
  ensureDismissedLoaded: () => ensureDismissedLoaded(),
  markDismissed: (s: string) => markDismissed(s),
  markUndismissed: (s: string) => markUndismissed(s),
}));
vi.mock('#lib/savedJobs.svelte.js', () => ({
  ensureSavedLoaded: vi.fn(),
  isSaved: () => false,
  markSaved: vi.fn(),
  markUnsaved: vi.fn(),
}));

const { JobCardActions } = await import('./jobCardActions.svelte.js');
const make = (onUnauthorized?: () => void, onHide?: (slug: string) => void) =>
  new JobCardActions(
    () => 'a',
    () => async () => {},
    () => onHide,
    onUnauthorized && (() => onUnauthorized),
  );

describe('JobCardActions session loss', () => {
  beforeEach(() => {
    userID = 'u1';
    dismissJob.mockReset();
    saveJob.mockReset();
    ensureDismissedLoaded.mockReset();
    markDismissed.mockClear();
    markUndismissed.mockClear();
  });

  it.each([
    { action: 'hide', request: dismissJob },
    { action: 'toggleSave', request: saveJob },
  ] as const)('ignores a delayed 401 from $action after an account switch', async ({ action, request }) => {
    const lost = vi.fn();
    const write = Promise.withResolvers<undefined>();
    request.mockReturnValueOnce(write.promise);
    const pending = make(lost)[action]();
    await vi.waitFor(() => expect(request).toHaveBeenCalledWith('a'));

    userID = 'u2';
    write.reject(new ApiError(401, 'unauthorized'));
    await pending;

    expect(lost).not.toHaveBeenCalled();
    expect(markUndismissed).not.toHaveBeenCalled();
  });

  it('does not offer Undo for a hide completed under a previous account', async () => {
    const onHide = vi.fn();
    const write = Promise.withResolvers<undefined>();
    dismissJob.mockReturnValueOnce(write.promise);
    const pending = make(undefined, onHide).hide();
    await vi.waitFor(() => expect(dismissJob).toHaveBeenCalledWith('a'));

    userID = 'u2';
    write.resolve(undefined);
    await pending;

    expect(onHide).not.toHaveBeenCalled();
  });

  it('hides only once the list of hidden jobs has landed, so the list never undoes it', async () => {
    const list = Promise.withResolvers<undefined>();
    ensureDismissedLoaded.mockReturnValueOnce(list.promise);
    const pending = make().hide();
    expect(markDismissed).not.toHaveBeenCalled();

    list.resolve(undefined);
    await pending;

    expect(markDismissed).toHaveBeenCalledExactlyOnceWith('a');
    expect(dismissJob).toHaveBeenCalledExactlyOnceWith('a');
  });

  it('drops a hide when the account changes before the list lands', async () => {
    const list = Promise.withResolvers<undefined>();
    ensureDismissedLoaded.mockReturnValueOnce(list.promise);
    const pending = make().hide();

    userID = 'u2';
    list.resolve(undefined);
    await pending;

    expect(markDismissed).not.toHaveBeenCalled();
    expect(dismissJob).not.toHaveBeenCalled();
  });

  it('tells an opted-in surface about a 401 on hide and on save, after the usual rollback', async () => {
    const lost = vi.fn();
    dismissJob.mockRejectedValue(new ApiError(401, 'unauthorized'));
    saveJob.mockRejectedValue(new ApiError(401, 'unauthorized'));
    const actions = make(lost);
    await actions.hide();
    await actions.toggleSave();
    expect(markUndismissed).toHaveBeenCalledWith('a');
    expect(lost).toHaveBeenCalledTimes(2);
  });

  it('keeps the silent rollback for every other surface and for other failures', async () => {
    const lost = vi.fn();
    dismissJob.mockRejectedValue(new ApiError(401, 'unauthorized'));
    await make().hide();
    dismissJob.mockRejectedValue(new ApiError(500, 'boom'));
    await make(lost).hide();
    expect(lost).not.toHaveBeenCalled();
  });
});
