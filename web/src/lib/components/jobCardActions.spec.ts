import { beforeEach, describe, expect, it, vi } from 'vitest';
import { ApiError } from '#lib/api-core.js';

const saveJob = vi.fn();
vi.mock('#lib/api.js', () => ({ api: { saveJob: (s: string) => saveJob(s) } }));
let userID = 'u1';
vi.mock('#lib/auth.svelte.js', () => ({ isAuthenticated: () => true, currentUser: () => ({ id: userID }) }));
vi.mock('#lib/signin.js', () => ({ promptSignIn: vi.fn() }));
const hideJob = vi.fn();
vi.mock('#lib/dismissedJobs.svelte.js', () => ({ hideJob: (s: string) => hideJob(s) }));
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
    hideJob.mockReset();
    saveJob.mockReset();
  });

  it.each([
    { action: 'hide', request: hideJob },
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
  });

  it('does not offer Undo for a hide completed under a previous account', async () => {
    const onHide = vi.fn();
    const write = Promise.withResolvers<undefined>();
    hideJob.mockReturnValueOnce(write.promise);
    const pending = make(undefined, onHide).hide();

    userID = 'u2';
    write.resolve(undefined);
    await pending;

    expect(onHide).not.toHaveBeenCalled();
  });

  it('tells an opted-in surface about a 401 on hide and on save, after the usual rollback', async () => {
    const lost = vi.fn();
    hideJob.mockRejectedValue(new ApiError(401, 'unauthorized'));
    saveJob.mockRejectedValue(new ApiError(401, 'unauthorized'));
    const actions = make(lost);
    await actions.hide();
    await actions.toggleSave();
    expect(lost).toHaveBeenCalledTimes(2);
  });

  it('keeps the silent rollback for every other surface and for other failures', async () => {
    const lost = vi.fn();
    hideJob.mockRejectedValue(new ApiError(401, 'unauthorized'));
    await make().hide();
    hideJob.mockRejectedValue(new ApiError(500, 'boom'));
    await make(lost).hide();
    expect(lost).not.toHaveBeenCalled();
  });
});
