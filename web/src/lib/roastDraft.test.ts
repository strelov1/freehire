import { describe, expect, it } from 'vitest';
import { PENDING_SIGNUP_MS, type DraftBackend } from './onboardingDraft';
import { createRoastDraftStore, draftUpload, roastArrival } from './roastDraft';

function memoryBackend(): DraftBackend & { value: unknown } {
  const b = {
    value: undefined as unknown,
    get: async () => b.value,
    put: async (v: unknown) => void (b.value = v),
    delete: async () => void (b.value = undefined),
  };
  return b;
}

describe('roastArrival', () => {
  const now = 1_000_000_000;
  const savedAt = now - 60_000;

  it('carries the CV into an account the sign-up created', () => {
    expect(roastArrival({ cv: 'x', fileName: '', savedAt }, { accountCreatedAt: savedAt + 5_000, now })).toBe('carry');
  });

  it('only offers it to an account that existed before', () => {
    expect(roastArrival({ cv: 'x', fileName: '', savedAt }, { accountCreatedAt: savedAt - 3600_000, now })).toBe(
      'offer',
    );
    expect(roastArrival({ cv: 'x', fileName: '', savedAt }, { accountCreatedAt: null, now })).toBe('offer');
  });

  it('discards a draft older than a sign-up may take', () => {
    const old = now - PENDING_SIGNUP_MS - 1;
    expect(roastArrival({ cv: 'x', fileName: '', savedAt: old }, { accountCreatedAt: now, now })).toBe('discard');
  });
});

describe('roastDraft store', () => {
  it('hands the draft back once and deletes it', async () => {
    const backend = memoryBackend();
    const store = createRoastDraftStore(async () => backend);
    await store.save({ cv: 'cv text', fileName: '', savedAt: 1 });
    expect(await store.take()).toEqual({ cv: 'cv text', fileName: '', savedAt: 1 });
    expect(await store.take()).toBeNull();
  });

  it('clears a draft nobody took', async () => {
    const backend = memoryBackend();
    const store = createRoastDraftStore(async () => backend);
    await store.save({ cv: 'cv text', fileName: '', savedAt: 1 });
    await store.clear();
    expect(await store.take()).toBeNull();
  });

  it('runs without a draft where IndexedDB is unavailable', async () => {
    const store = createRoastDraftStore(async () => null);
    await store.save({ cv: 'cv text', fileName: '', savedAt: 1 });
    expect(await store.take()).toBeNull();
  });
});

describe('draftUpload', () => {
  it('sends a PDF back up as the file it was', () => {
    const up = draftUpload({ cv: new Blob(['%PDF'], { type: 'application/pdf' }), fileName: 'me.pdf', savedAt: 1 });
    expect(up).toBeInstanceOf(File);
    expect((up as File).name).toBe('me.pdf');
  });
});
