import { describe, expect, it } from 'vitest';
import { PENDING_SIGNUP_MS, type ConsumableDraftBackend } from './onboardingDraft';
import { createRoastDraftStore, draftUpload } from './roastDraft';

function memoryBackend(): ConsumableDraftBackend & { value: unknown } {
  const b = {
    value: undefined as unknown,
    get: async () => b.value,
    put: async (v: unknown) => void (b.value = v),
    delete: async () => void (b.value = undefined),
    async take() {
      const value = b.value;
      b.value = undefined;
      return value;
    },
  };
  return b;
}

describe('roastDraft store', () => {
  it('hands the draft back once and deletes it', async () => {
    const backend = memoryBackend();
    const store = createRoastDraftStore(async () => backend);
    const savedAt = Date.now();
    await store.save({ cv: 'cv text', fileName: '', savedAt });
    expect(await store.take()).toEqual({ cv: 'cv text', fileName: '', savedAt });
    expect(await store.take()).toBeNull();
  });

  it('consumes an expired draft without returning it', async () => {
    const backend = memoryBackend();
    const store = createRoastDraftStore(async () => backend);
    await store.save({ cv: 'cv text', fileName: '', savedAt: Date.now() - PENDING_SIGNUP_MS - 1 });
    expect(await store.take()).toBeNull();
    expect(backend.value).toBeUndefined();
  });

  it('clears a draft nobody took', async () => {
    const backend = memoryBackend();
    const store = createRoastDraftStore(async () => backend);
    const savedAt = Date.now();
    await store.save({ cv: 'cv text', fileName: '', savedAt });
    await store.clear();
    expect(await store.take()).toBeNull();
  });

  it('runs without a draft where IndexedDB is unavailable', async () => {
    const store = createRoastDraftStore(async () => null);
    const savedAt = Date.now();
    await store.save({ cv: 'cv text', fileName: '', savedAt });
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
