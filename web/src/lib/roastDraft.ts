// The CV a /roast visitor checked, held in the browser for the hop through sign-up so the new
// account starts with it (stored, and its roles and skills in the profile) instead of an
// empty page asking for the same file again.
//
// Same rules as the onboarding draft (#lib/onboardingDraft): IndexedDB, because the hop may
// be an OAuth round trip and the CV a multi-megabyte PDF; written only when the visitor
// leaves for the sign-in page; read back once and deleted, or deleted unread when the visitor
// is back on /roast; nothing about the CV reaches the server before the account exists. Every
// operation is best-effort.

import { openIndexedDb, PENDING_SIGNUP_MS, type ConsumableDraftBackend } from './onboardingDraft';

export interface RoastDraft {
  /** The CV as roasted: a PDF, or pasted text. */
  cv: Blob | string;
  fileName: string;
  /** When the visitor left for the sign-in page (epoch ms). */
  savedAt: number;
}

function isRoastDraft(v: unknown): v is RoastDraft {
  return (
    v !== null &&
    typeof v === 'object' &&
    'cv' in v &&
    (v.cv instanceof Blob || typeof v.cv === 'string') &&
    'fileName' in v &&
    typeof v.fileName === 'string' &&
    'savedAt' in v &&
    typeof v.savedAt === 'number' &&
    Number.isFinite(v.savedAt)
  );
}

export function createRoastDraftStore(open: () => Promise<ConsumableDraftBackend | null>) {
  // One operation at a time, in the order asked: /roast's clear-on-arrival must not land
  // after a save the visitor triggered a moment later.
  let queue: Promise<unknown> = Promise.resolve();

  function attempt<T>(fn: (b: ConsumableDraftBackend) => Promise<T>, fallback: T): Promise<T> {
    const run = queue.then(async () => {
      try {
        const backend = await open();
        return backend ? await fn(backend) : fallback;
      } catch {
        return fallback;
      }
    });
    queue = run;
    return run;
  }

  return {
    save(draft: RoastDraft): Promise<void> {
      return attempt((b) => b.put(draft), undefined);
    },
    clear(): Promise<void> {
      return attempt((b) => b.delete(), undefined);
    },
    /** The draft, deleted on the way: single use, whatever the caller does with it. */
    take(): Promise<RoastDraft | null> {
      return attempt(async (b) => {
        const v = await b.take();
        return isRoastDraft(v) && Date.now() - v.savedAt <= PENDING_SIGNUP_MS ? v : null;
      }, null);
    },
  };
}

export const roastDraft = createRoastDraftStore(() => openIndexedDb('roast'));

/** The CV onboarding just read, handed to the /roast tab its "check in detail" link opens,
 *  so that page checks it straight away instead of asking for the same file again. Each
 *  link carries its own id, so two onboarding tabs never hand over each other's CV; and its
 *  own key, apart from the sign-up draft /roast deletes on arrival. */
export function roastHandoff(id: string) {
  return createRoastDraftStore(() => openIndexedDb(`roast-handoff:${id}`));
}

/** The query parameter on /roast that names the handoff on its way (#roastHandoff). */
export const HANDOFF_PARAM = 'handoff';

/** The draft as the upload API takes it: a PDF goes up as the file it was. */
export function draftUpload(draft: RoastDraft): File | string {
  if (typeof draft.cv === 'string') return draft.cv;
  return new File([draft.cv], draft.fileName || 'cv.pdf', { type: draft.cv.type || 'application/pdf' });
}
