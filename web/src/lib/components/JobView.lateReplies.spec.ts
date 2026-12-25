import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { tick } from 'svelte';
import type { Job, UserJob } from '#lib/types.js';
import { resetUserStores } from '#lib/userResource.svelte.js';
import { isSaved } from '#lib/savedJobs.svelte.js';
import { ensureDismissedLoaded, isDismissed } from '#lib/dismissedJobs.svelte.js';
import JobView from './JobView.svelte';

// The late-reply cases of JobView, apart from JobView.spec.ts for the file size limit.

vi.mock('$app/env', () => ({ browser: true }));
vi.mock('$app/state', () => ({
  page: { data: { locale: 'en' }, url: new URL('http://localhost/jobs/acme-job'), state: {} },
}));
vi.mock('$app/paths', () => ({ resolve: (p: string) => p, base: '', assets: '' }));
vi.mock('$app/navigation', () => ({ goto: vi.fn() }));
vi.mock('#lib/auth.svelte.js', () => ({ isAuthenticated: () => true, currentUser: () => ({ id: 7 }) }));
vi.mock('#lib/analytics.js', () => ({ track() {} }));

const {
  saveJob,
  unsaveJob,
  dismissJob,
  undismissJob,
  listDismissedSlugs,
  autoApplyJob,
  getJob,
  myPlan,
  recordJobView,
} = vi.hoisted(() => ({
  saveJob: vi.fn(),
  unsaveJob: vi.fn(),
  dismissJob: vi.fn(),
  undismissJob: vi.fn(),
  listDismissedSlugs: vi.fn(),
  autoApplyJob: vi.fn(),
  getJob: vi.fn(),
  myPlan: vi.fn(),
  recordJobView: vi.fn(),
}));
vi.mock('#lib/api.js', () => ({
  ApiError: class extends Error {},
  RESUME_MAX_MB: 10,
  api: {
    saveJob,
    unsaveJob,
    dismissJob,
    undismissJob,
    listDismissedSlugs,
    autoApplyJob,
    getJob,
    myPlan,
    recordJobView,
    listAppliedCompanySlugs: async () => [],
    listSavedSlugs: async () => [],
    getProfile: async () => null,
    getCompany: async () => ({ company: null }),
    countThreads: async () => 0,
    listThreads: async () => ({ threads: [], nextCursor: undefined }),
    getMatchAnalysis: async () => null,
  },
}));

const job: Job = {
  public_slug: 'acme-job',
  source: 'greenhouse',
  manually_added: false,
  external_id: '1',
  url: 'https://example.test/apply',
  title: 'Engineer',
  company: 'Acme',
  company_slug: 'acme',
  location: '',
  description: 'Build things.',
  countries: [],
  regions: [],
  cities: [],
  metros: [],
  skills: [],
  collections: [],
  perks: [],
  engagement: [],
  enrichment: {},
  enrichment_version: 0,
  view_count: 0,
  applied_count: 0,
  upvote_count: 0,
  downvote_count: 0,
  my_vote: 0,
};

beforeEach(() => {
  vi.stubGlobal(
    'IntersectionObserver',
    class {
      observe() {}
      disconnect() {}
    },
  );
  resetUserStores();
  saveJob.mockReset();
  unsaveJob.mockReset();
  dismissJob.mockReset();
  undismissJob.mockReset();
  listDismissedSlugs.mockReset().mockResolvedValue([]);
  autoApplyJob.mockReset();
  getJob.mockReset();
  myPlan.mockReset().mockResolvedValue(null);
  recordJobView.mockReset().mockResolvedValue(null);
});

// One JobView serves every job the reader moves through, so a reply can arrive for a job
// that is no longer on screen, or after a newer reply about the same one.
describe('per-job replies that land late', () => {
  const globex: Job = { ...job, public_slug: 'globex-job', company: 'Globex', company_slug: 'globex' };
  const interaction = (over: Partial<UserJob> = {}): UserJob => ({
    job_id: 1,
    viewed_at: '2026-10-31T12:00:00Z',
    applied_at: null,
    saved_at: null,
    dismissed_at: null,
    stage: null,
    notes: null,
    ...over,
  });
  const savedReply = interaction({ saved_at: '2026-10-31T12:00:00Z', stage: 'saved' });

  async function land<T>(deferred: PromiseWithResolvers<T>, value: T) {
    deferred.resolve(value);
    await deferred.promise;
    await tick();
  }

  async function clickSave() {
    const [save] = screen.getAllByRole('button', { name: 'Save to board' });
    if (!save) throw new Error('Missing save button');
    await fireEvent.click(save);
  }

  const boardButtons = () => screen.queryAllByRole('button', { name: /your board/i });

  async function saveThenMoveOn() {
    const reply = Promise.withResolvers<UserJob>();
    saveJob.mockReturnValue(reply.promise);
    const view = render(JobView, { job });
    await clickSave();
    expect(saveJob).toHaveBeenCalledExactlyOnceWith('acme-job');
    await view.rerender({ job: globex });
    return reply;
  }

  it('keeps a save reply for the previous job off the next one', async () => {
    const reply = await saveThenMoveOn();
    await land(reply, interaction({ ...savedReply, applied_at: '2026-10-31T12:00:00Z', stage: 'applied' }));

    expect(screen.queryByText('Applied')).toBeNull();
    expect(boardButtons()).toHaveLength(0);
    // The saved set is keyed by slug, so the job that was saved still reads as saved.
    expect(isSaved('acme-job')).toBe(true);
    expect(isSaved('globex-job')).toBe(false);
  });

  it('never unsaves the next job after a late save reply', async () => {
    const reply = await saveThenMoveOn();
    await land(reply, savedReply);

    await clickSave();

    expect(unsaveJob).not.toHaveBeenCalled();
    expect(saveJob).toHaveBeenLastCalledWith('globex-job');
  });

  it('shows a saved job as saved and unsaves it on the next click', async () => {
    saveJob.mockResolvedValue(savedReply);
    unsaveJob.mockResolvedValue(interaction());
    render(JobView, { job });
    await clickSave();
    await waitFor(() => expect(boardButtons()).not.toHaveLength(0));

    const [onBoard] = boardButtons();
    if (!onBoard) throw new Error('Missing saved button');
    await fireEvent.click(onBoard);

    expect(unsaveJob).toHaveBeenCalledExactlyOnceWith('acme-job');
    await waitFor(() => expect(boardButtons()).toHaveLength(0));
  });

  it('keeps a save reply over a slower view record', async () => {
    const viewReply = Promise.withResolvers<UserJob>();
    recordJobView.mockReturnValue(viewReply.promise);
    saveJob.mockResolvedValue(savedReply);
    render(JobView, { job });
    await clickSave();
    await waitFor(() => expect(boardButtons()).not.toHaveLength(0));
    const shown = boardButtons().length;

    await land(viewReply, interaction()); // recorded before the save, arriving after it

    expect(boardButtons()).toHaveLength(shown);
  });

  // Opened, saved, left and opened again: the first visit's record predates the save.
  it('ignores the view record of an earlier visit to the same job', async () => {
    const [first, again] = [Promise.withResolvers<UserJob>(), Promise.withResolvers<UserJob>()];
    recordJobView.mockReturnValueOnce(first.promise).mockResolvedValueOnce(interaction());
    recordJobView.mockReturnValueOnce(again.promise);
    saveJob.mockResolvedValue(savedReply);
    const view = render(JobView, { job });
    await clickSave();
    await waitFor(() => expect(boardButtons()).not.toHaveLength(0));
    await view.rerender({ job: globex });
    await view.rerender({ job });

    await land(first, interaction());
    await land(again, savedReply);

    expect(boardButtons()).not.toHaveLength(0);
  });

  const hiddenReply = interaction({ dismissed_at: '2026-10-31T12:00:00Z' });
  const hideButtons = () => screen.queryAllByRole('button', { name: 'Hide this job' });
  const undoHide = () => screen.queryByRole('button', { name: 'Undo hide' });

  async function clickHide() {
    const [hide] = hideButtons();
    if (!hide) throw new Error('Missing hide button');
    await fireEvent.click(hide);
  }

  const clickUndo = async () => fireEvent.click(await screen.findByRole('button', { name: 'Undo hide' }));

  it('hides a job and takes it back on the same page', async () => {
    dismissJob.mockResolvedValue(hiddenReply);
    undismissJob.mockResolvedValue(interaction());
    render(JobView, { job });
    await clickHide();
    expect(await screen.findByText('Job hidden')).not.toBeNull();
    expect(dismissJob).toHaveBeenCalledExactlyOnceWith('acme-job');
    expect(hideButtons()).toHaveLength(0);
    expect(isDismissed('acme-job')).toBe(true);

    await fireEvent.click(screen.getByRole('button', { name: 'Undo hide' }));
    await waitFor(() => expect(screen.queryByText('Job hidden')).toBeNull());
    expect(undismissJob).toHaveBeenCalledExactlyOnceWith('acme-job');
    expect(hideButtons()).not.toHaveLength(0);
    expect(isDismissed('acme-job')).toBe(false);
  });

  it('says that a job hidden earlier is hidden', async () => {
    recordJobView.mockResolvedValue(hiddenReply);
    render(JobView, { job });

    expect(await screen.findByText('Job hidden')).not.toBeNull();
    expect(hideButtons()).toHaveLength(0);
  });

  it('leaves the job as it was when hiding fails, and hides it on the next try', async () => {
    const reply = Promise.withResolvers<UserJob>();
    dismissJob.mockReturnValueOnce(reply.promise).mockResolvedValueOnce(hiddenReply);
    render(JobView, { job });
    await clickHide();
    reply.reject(new Error('boom'));
    await reply.promise.catch(() => {});
    await tick();

    expect(screen.queryByText('Job hidden')).toBeNull();
    expect(isDismissed('acme-job')).toBe(false);

    await clickHide();
    expect(await screen.findByText('Job hidden')).not.toBeNull();
  });

  it('keeps a hide reply for the previous job off the next one', async () => {
    const reply = Promise.withResolvers<UserJob>();
    dismissJob.mockReturnValue(reply.promise);
    const view = render(JobView, { job });
    await clickHide();
    await view.rerender({ job: globex });
    await land(reply, hiddenReply);

    // The feed's set is keyed by slug, so the job that was hidden still leaves the feed.
    await waitFor(() => expect(isDismissed('acme-job')).toBe(true));
    expect(isDismissed('globex-job')).toBe(false);
    expect(screen.queryByText('Job hidden')).toBeNull();
    expect(hideButtons()).not.toHaveLength(0);
  });

  // An undo sent before the hide is recorded could be overtaken by it.
  it('offers no undo for a hide still on its way when the reader comes back to the job', async () => {
    const reply = Promise.withResolvers<UserJob>();
    dismissJob.mockReturnValue(reply.promise);
    recordJobView.mockResolvedValue(interaction());
    const view = render(JobView, { job });
    await clickHide();
    await view.rerender({ job: globex });
    await view.rerender({ job });
    await tick();
    expect(undoHide()).toBeNull();

    await land(reply, hiddenReply);
    await waitFor(() => expect(undoHide()).not.toBeNull());
  });

  // The view recorded on the way back can already know of the hide, and bring Undo with it.
  it.each([
    ['before', ['hide', 'undo']],
    ['after', ['undo', 'hide']],
  ] as const)('leaves an undone hide undone when the hide is answered %s the undo', async (_place, order) => {
    const replies = { hide: Promise.withResolvers<UserJob>(), undo: Promise.withResolvers<UserJob>() };
    const records = { hide: hiddenReply, undo: interaction() };
    dismissJob.mockReturnValue(replies.hide.promise);
    undismissJob.mockReturnValue(replies.undo.promise);
    const view = render(JobView, { job });
    await clickHide();
    await view.rerender({ job: globex });
    recordJobView.mockResolvedValue(hiddenReply);
    await view.rerender({ job });
    await clickUndo();
    for (const action of order) await land(replies[action], records[action]);

    expect(undoHide()).toBeNull();
    expect(isDismissed('acme-job')).toBe(false);
  });

  it('keeps a hide over the late answer to the second click of a double undo', async () => {
    const late = Promise.withResolvers<UserJob>();
    recordJobView.mockResolvedValue(hiddenReply);
    undismissJob.mockResolvedValueOnce(interaction()).mockReturnValueOnce(late.promise);
    dismissJob.mockResolvedValue(hiddenReply);
    render(JobView, { job });
    const undo = await screen.findByRole('button', { name: 'Undo hide' });
    await Promise.all([fireEvent.click(undo), fireEvent.click(undo)]);
    expect(undismissJob).toHaveBeenCalledTimes(2);
    await waitFor(() => expect(hideButtons()).not.toHaveLength(0));
    await clickHide();
    await waitFor(() => expect(undoHide()).not.toBeNull());

    await land(late, interaction());
    expect(undoHide()).not.toBeNull();
    expect(isDismissed('acme-job')).toBe(true);
  });

  it.each([
    { action: 'hide', before: interaction(), after: hiddenReply },
    { action: 'undo', before: hiddenReply, after: interaction() },
  ])('shows the answer to the $action on the page opened anew before it', async ({ before, after }) => {
    const reply = Promise.withResolvers<UserJob>();
    recordJobView.mockResolvedValue(before);
    dismissJob.mockReturnValue(reply.promise);
    undismissJob.mockReturnValue(reply.promise);
    const view = render(JobView, { job });
    await (before === hiddenReply ? clickUndo() : clickHide());
    view.unmount();
    render(JobView, { job });
    await waitFor(() => expect(recordJobView).toHaveBeenCalledTimes(2));
    await tick();
    expect(undoHide() !== null).toBe(before === hiddenReply);

    await land(reply, after);
    await waitFor(() => expect(undoHide() !== null).toBe(after === hiddenReply));
  });

  it('keeps a job hidden when the list of hidden jobs was asked for before the hide', async () => {
    const list = Promise.withResolvers<string[]>();
    listDismissedSlugs.mockReturnValue(list.promise);
    void ensureDismissedLoaded(); // the feed the reader came from
    dismissJob.mockResolvedValue(hiddenReply);
    render(JobView, { job });
    await clickHide();
    await land(list, []);

    expect(await screen.findByText('Job hidden')).not.toBeNull();
    expect(isDismissed('acme-job')).toBe(true);
  });

  // Each reply is the record as its own action left it, so neither one carries the other's mark.
  it.each([
    ['save', 'hide'],
    ['hide', 'save'],
  ] as const)('keeps both marks when a %s is answered before a %s', async (first, second) => {
    const replies = { save: Promise.withResolvers<UserJob>(), hide: Promise.withResolvers<UserJob>() };
    const records = { save: savedReply, hide: hiddenReply };
    saveJob.mockReturnValue(replies.save.promise);
    dismissJob.mockReturnValue(replies.hide.promise);
    render(JobView, { job });
    await clickSave();
    await clickHide();
    await land(replies[first], records[first]);
    await land(replies[second], records[second]);

    await waitFor(() => expect(undoHide()).not.toBeNull());
    expect(boardButtons()).not.toHaveLength(0);
  });

  async function startAutoApply() {
    myPlan.mockResolvedValue({ plan: 'pro', resets_at: '2026-12-01T00:00:00Z', allowances: [] });
    getJob.mockImplementation(async (slug: string) => ({
      ...(slug === 'acme-job' ? job : globex),
      auto_apply_status: null,
    }));
    const reply = Promise.withResolvers<{ status: string }>();
    autoApplyJob.mockReturnValue(reply.promise);
    const view = render(JobView, { job: { ...job, auto_apply_available: true } });
    const [button] = await screen.findAllByRole('button', { name: /^Auto-apply/ });
    if (!button) throw new Error('Missing auto-apply button');
    await fireEvent.click(button);
    expect(autoApplyJob).toHaveBeenCalledExactlyOnceWith('acme-job');
    const moveOn = async () => {
      await view.rerender({ job: { ...globex, auto_apply_available: true } });
      await waitFor(() => expect(getJob).toHaveBeenCalledWith('globex-job')); // overlay re-read for B
    };
    return { reply, moveOn };
  }

  it('says the job on screen is queued once its auto-apply request succeeds', async () => {
    const { reply } = await startAutoApply();
    await land(reply, { status: 'queued' });

    expect(screen.getByText(/preparing a tailored CV/)).not.toBeNull();
  });

  it('does not queue the next job on a late auto-apply reply', async () => {
    const { reply, moveOn } = await startAutoApply();
    await moveOn();
    await land(reply, { status: 'queued' });

    expect(screen.queryByText(/preparing a tailored CV/)).toBeNull();
    expect(screen.queryByRole('link', { name: 'Track progress →' })).toBeNull();
    expect(screen.queryByRole('button', { name: /queued/i })).toBeNull();
  });

  it.each([
    ['shows a failed auto-apply on its own job', false, 1],
    ['keeps a late auto-apply failure off the next job', true, 0],
  ])('%s', async (_name, movesOn, shown) => {
    const { reply, moveOn } = await startAutoApply();
    if (movesOn) await moveOn();
    reply.reject(new Error('boom'));
    await reply.promise.catch(() => {});
    await tick();

    expect(screen.queryAllByText('Something went wrong — please try again.')).toHaveLength(shown);
  });
});
