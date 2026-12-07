// The CV a /roast visitor checked, held in the browser for the hop through sign-up so the new
// account starts with it (stored, and its roles and skills in the profile) instead of an
// empty page asking for the same file again.
//
// Same rules as the onboarding draft (#lib/onboardingDraft): IndexedDB, because the hop may
// be an OAuth round trip and the CV a multi-megabyte PDF; written only when the visitor
// leaves for the sign-in page; read back once and deleted, or deleted unread when the visitor
// is back on /roast; nothing about the CV reaches the server before the account exists. Every
// operation is best-effort.

import { openIndexedDb, PENDING_SIGNUP_MS, type DraftBackend } from './onboardingDraft';

export interface RoastDraft {
  /** The CV as roasted: a PDF, or pasted text. */
  cv: Blob | string;
  fileName: string;
  /** When the visitor left for the sign-in page (epoch ms). */
  savedAt: number;
}

/** What the arrival page does with the draft. Only a fresh sign-up from this browser counts.
 *  The draft may be somebody else's in a shared browser, so it reaches an account on its own
 *  only when that account was created by this sign-up; one that existed before is merely
 *  offered it, to save with an explicit click. */
export type RoastArrival = 'carry' | 'offer' | 'discard';

/** How far the browser's clock may run ahead of the server's (see onboardingDraft). */
const CLOCK_SKEW_MS = 2 * 60 * 1000;

export function roastArrival(draft: RoastDraft, ctx: { accountCreatedAt: number | null; now: number }): RoastArrival {
  if (ctx.now - draft.savedAt > PENDING_SIGNUP_MS) return 'discard';
  const createdBySignup = ctx.accountCreatedAt != null && ctx.accountCreatedAt >= draft.savedAt - CLOCK_SKEW_MS;
  return createdBySignup ? 'carry' : 'offer';
}

function isRoastDraft(v: unknown): v is RoastDraft {
  if (!v || typeof v !== 'object') return false;
  const d = v as Record<string, unknown>;
  return (d.cv instanceof Blob || typeof d.cv === 'string') && typeof d.savedAt === 'number';
}

export function createRoastDraftStore(open: () => Promise<DraftBackend | null>) {
  // One operation at a time, in the order asked: /roast's clear-on-arrival must not land
  // after a save the visitor triggered a moment later.
  let queue: Promise<unknown> = Promise.resolve();

  function attempt<T>(fn: (b: DraftBackend) => Promise<T>, fallback: T): Promise<T> {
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
        const v = await b.get();
        if (v === undefined) return null;
        await b.delete();
        return isRoastDraft(v) ? v : null;
      }, null);
    },
  };
}

export const roastDraft = createRoastDraftStore(() => openIndexedDb('roast'));

/** The draft as the upload API takes it: a PDF goes up as the file it was. */
export function draftUpload(draft: RoastDraft): File | string {
  if (typeof draft.cv === 'string') return draft.cv;
  return new File([draft.cv], draft.fileName || 'cv.pdf', { type: draft.cv.type || 'application/pdf' });
}
