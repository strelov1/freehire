import { beforeEach, describe, expect, it, vi } from 'vitest';

// The store only runs its load in a browser; the components project's stub says otherwise.
vi.mock('$app/env', () => ({ browser: true }));

const { listDismissedSlugs, dismissJob, undismissJob } = vi.hoisted(() => ({
  listDismissedSlugs: vi.fn(),
  dismissJob: vi.fn(),
  undismissJob: vi.fn(),
}));
vi.mock('#lib/api.js', () => ({ api: { listDismissedSlugs, dismissJob, undismissJob } }));

import type { UserJob } from '#lib/types.js';
import { resetUserStores } from '#lib/userResource.svelte.js';
import { ensureDismissedLoaded, hideJob, isDismissed, readDismissed, unhideJob } from './dismissedJobs.svelte';
import { HiddenJobUndo } from './components/hiddenJobUndo.svelte';

const record = (hidden: boolean) => ({ dismissed_at: hidden ? '2026-12-25T12:00:00Z' : null }) as UserJob;

beforeEach(() => {
  resetUserStores();
  listDismissedSlugs.mockReset();
  dismissJob.mockReset().mockResolvedValue(record(true));
  undismissJob.mockReset().mockResolvedValue(record(false));
});

describe('hiding a job and taking that back', () => {
  it('shows at once and is sent in order, without holding up another job', async () => {
    const [hide, undo] = [Promise.withResolvers<UserJob>(), Promise.withResolvers<UserJob>()];
    dismissJob.mockReturnValueOnce(hide.promise);
    undismissJob.mockReturnValueOnce(undo.promise);
    const hiding = hideJob('acme-job');
    expect(isDismissed('acme-job')).toBe(true);
    const undoing = unhideJob('acme-job');
    expect(isDismissed('acme-job')).toBe(false);
    await hideJob('globex-job');
    expect(isDismissed('globex-job')).toBe(true);
    expect(undismissJob).not.toHaveBeenCalled();

    hide.resolve(record(true));
    await hiding;
    await vi.waitFor(() => expect(undismissJob).toHaveBeenCalledExactlyOnceWith('acme-job'));
    expect(isDismissed('acme-job')).toBe(false); // the hide is through, the undo is not
    undo.resolve(record(false));
    await undoing;
    expect(isDismissed('acme-job')).toBe(false);
  });

  it.each([
    { refused: 'the hide', requests: [dismissJob], hidden: false },
    { refused: 'the undo', requests: [undismissJob], hidden: true },
    { refused: 'both', requests: [dismissJob, undismissJob], hidden: false },
  ])('ends as the server has it when it refuses $refused', async ({ requests, hidden }) => {
    for (const request of requests) request.mockRejectedValue(new Error('refused'));
    const results = await Promise.allSettled([hideJob('acme-job'), unhideJob('acme-job')]);

    expect(results.filter(({ status }) => status === 'rejected')).toHaveLength(requests.length);
    expect(isDismissed('acme-job')).toBe(hidden);
  });

  it('leaves the next account alone', async () => {
    const hide = Promise.withResolvers<UserJob>();
    dismissJob.mockReturnValueOnce(hide.promise).mockReturnValueOnce(hide.promise);
    const earlier = [hideJob('acme-job'), unhideJob('acme-job'), hideJob('globex-job')];
    await vi.waitFor(() => expect(dismissJob).toHaveBeenCalledTimes(2));
    resetUserStores();
    await hideJob('acme-job');

    hide.resolve(record(true));
    await Promise.all(earlier);
    expect(undismissJob).not.toHaveBeenCalled();
    expect(isDismissed('acme-job')).toBe(true);
    expect(isDismissed('globex-job')).toBe(false);
  });

  it.each([
    { answer: 'accepts', refused: false },
    { answer: 'refuses', refused: true },
  ])('follows the server when it $answer the undo of the toast', async ({ refused }) => {
    if (refused) undismissJob.mockRejectedValue(new Error('refused'));
    await hideJob('acme-job');
    const toast = new HiddenJobUndo();
    toast.onHide('acme-job');
    const undoing = toast.undo();
    expect(isDismissed('acme-job')).toBe(false);
    await undoing;
    expect(isDismissed('acme-job')).toBe(refused);
  });
});

describe('a read of the marks', () => {
  // Both learn whether acme-job is hidden: the list of the feed, and the view of the job's page.
  const reads = {
    list: (answer: Promise<boolean>) => {
      listDismissedSlugs.mockReturnValue(answer.then((hidden) => (hidden ? ['acme-job', 'other-job'] : ['other-job'])));
      return ensureDismissedLoaded();
    },
    view: (answer: Promise<boolean>) => readDismissed('acme-job', answer.then(record)),
  };
  const writes = {
    hide: { send: hideJob, request: dismissJob, hidden: true },
    undo: { send: unhideJob, request: undismissJob, hidden: false },
  };
  const cases = (['list', 'view'] as const).flatMap((read) =>
    (['hide', 'undo'] as const).flatMap((write) =>
      (['accepted', 'refused'] as const).flatMap((outcome) =>
        (['before', 'during'] as const).flatMap((asked) =>
          (['during', 'after'] as const).map((answered) => ({ read, write, outcome, asked, answered })),
        ),
      ),
    ),
  );

  it.each(['list', 'view'] as const)('is taken from the %s', async (read) => {
    await reads[read](Promise.resolve(true));
    expect(isDismissed('acme-job')).toBe(true);
    expect(isDismissed('other-job')).toBe(read === 'list');
  });

  it.each(cases)(
    'with a $outcome $write the $read has not seen, asked $asked and answered $answered it, ends as the server has it',
    async ({ read, write, outcome, asked, answered }) => {
      const { send, request, hidden } = writes[write];
      const [writeReply, readReply] = [Promise.withResolvers<UserJob>(), Promise.withResolvers<boolean>()];
      request.mockReturnValueOnce(writeReply.promise);
      const early = asked === 'before' ? reads[read](readReply.promise) : undefined;
      const writing = Promise.allSettled([send('acme-job')]);
      const reading = early ?? reads[read](readReply.promise);
      const answerRead = () => {
        readReply.resolve(!hidden);
        return reading;
      };

      if (answered === 'during') await answerRead();
      expect(isDismissed('acme-job')).toBe(hidden);
      if (outcome === 'accepted') writeReply.resolve(record(hidden));
      else writeReply.reject(new Error('refused'));
      await writing;
      if (answered === 'after') await answerRead();
      expect(isDismissed('acme-job')).toBe(outcome === 'accepted' ? hidden : !hidden);
    },
  );

  it.each([
    { older: 'view', newer: 'view', first: 'older' },
    { older: 'view', newer: 'view', first: 'newer' },
    { older: 'view', newer: 'list', first: 'older' },
    { older: 'view', newer: 'list', first: 'newer' },
    { older: 'list', newer: 'view', first: 'older' },
    { older: 'list', newer: 'view', first: 'newer' },
  ] as const)('gives way to a newer one: a $older, then a $newer, the $first answered first', async (order) => {
    const replies = { older: Promise.withResolvers<boolean>(), newer: Promise.withResolvers<boolean>() };
    const reading = {
      older: reads[order.older](replies.older.promise),
      newer: reads[order.newer](replies.newer.promise),
    };
    for (const which of [order.first, order.first === 'older' ? 'newer' : 'older'] as const) {
      replies[which].resolve(which === 'newer');
      await reading[which];
    }
    expect(isDismissed('acme-job')).toBe(true);
  });

  it('is dropped when the reader has signed out meanwhile', async () => {
    const view = Promise.withResolvers<boolean>();
    const reading = reads.view(view.promise);
    resetUserStores();
    view.resolve(true);
    await reading;
    expect(isDismissed('acme-job')).toBe(false);
  });
});
