import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { Answers } from './generated/contracts';

// Two dropdowns picked a moment apart send two saves; the last pick must be the one that
// stays. A save answering after sign-out must not leave the old account's answers behind.

const { getScreeningAnswers, updateScreeningAnswers } = vi.hoisted(() => ({
  getScreeningAnswers: vi.fn(),
  updateScreeningAnswers: vi.fn(),
}));
vi.mock('#lib/api.js', () => ({ api: { getScreeningAnswers, updateScreeningAnswers } }));

const { screeningStore } = await import('./screening.svelte');

const save = (given: Answers) => screeningStore.save((stored) => ({ ...stored, ...given }));

function deferred<T>() {
  let resolve!: (v: T) => void;
  const promise = new Promise<T>((r) => (resolve = r));
  return { promise, resolve };
}

beforeEach(() => {
  getScreeningAnswers.mockReset().mockResolvedValue(null);
  updateScreeningAnswers.mockReset();
  screeningStore.reset();
});

describe('screeningStore.save', () => {
  it('sends saves one at a time, in the order they were made', async () => {
    const first = deferred<object>();
    updateScreeningAnswers.mockReturnValueOnce(first.promise).mockResolvedValueOnce({ willing_to_relocate: true });

    const a = save({ willing_to_relocate: false });
    const b = save({ willing_to_relocate: true });
    await vi.waitFor(() => expect(updateScreeningAnswers).toHaveBeenCalledTimes(1));

    first.resolve({ willing_to_relocate: false });
    await Promise.all([a, b]);
    expect(updateScreeningAnswers).toHaveBeenNthCalledWith(2, { willing_to_relocate: true });
    expect(screeningStore.answers).toEqual({ willing_to_relocate: true });
  });

  it('does not send a save still queued when the account signs out', async () => {
    const first = deferred<object>();
    updateScreeningAnswers.mockReturnValueOnce(first.promise);

    const a = save({ age_18_or_older: true });
    const b = save({ willing_to_relocate: true });
    await vi.waitFor(() => expect(updateScreeningAnswers).toHaveBeenCalledTimes(1));
    screeningStore.reset();
    first.resolve({ age_18_or_older: true });
    await Promise.all([a, b]);

    expect(updateScreeningAnswers).toHaveBeenCalledTimes(1);
  });

  it('sends nothing when the account signs out while the save is reading', async () => {
    const read = deferred<object>();
    getScreeningAnswers.mockReturnValueOnce(read.promise);

    const saving = save({ age_18_or_older: true });
    await vi.waitFor(() => expect(getScreeningAnswers).toHaveBeenCalledOnce());
    screeningStore.reset();
    read.resolve({});
    await saving;

    expect(updateScreeningAnswers).not.toHaveBeenCalled();
  });

  it('drops an answer that lands after sign-out', async () => {
    const pending = deferred<object>();
    updateScreeningAnswers.mockReturnValueOnce(pending.promise);

    const saving = save({ age_18_or_older: true });
    await vi.waitFor(() => expect(updateScreeningAnswers).toHaveBeenCalledOnce());
    screeningStore.reset();
    pending.resolve({ age_18_or_older: true });
    await saving;

    expect(screeningStore.answers).toBeNull();
  });
});

describe('what a save sends', () => {
  it('leaves out the answers the edit did not change, and names the ones it withdrew', async () => {
    getScreeningAnswers.mockResolvedValue({
      age_18_or_older: true,
      desired_salary_amount: 120000,
      notice_period_days: 30,
    });
    updateScreeningAnswers.mockResolvedValue({});

    await screeningStore.save(() => ({ age_18_or_older: true, notice_period_days: 60 }));

    expect(updateScreeningAnswers).toHaveBeenCalledWith({ notice_period_days: 60, clear: ['desired_salary_amount'] });
  });

  it('withdraws a list with nothing left in it', async () => {
    getScreeningAnswers.mockResolvedValue({ authorized_countries: ['pl'] });
    updateScreeningAnswers.mockResolvedValue({});
    await save({ authorized_countries: [] });
    expect(updateScreeningAnswers).toHaveBeenCalledWith({ clear: ['authorized_countries'] });
  });

  it('sends nothing when the stored answers cannot be read', async () => {
    getScreeningAnswers.mockRejectedValue(new Error('offline'));
    await expect(save({ age_18_or_older: true })).rejects.toThrow('offline');
    expect(updateScreeningAnswers).not.toHaveBeenCalled();
  });
});
