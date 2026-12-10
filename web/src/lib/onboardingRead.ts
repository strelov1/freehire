// The onboarding's two ways to read a CV in, apart from the page: a PDF, and a public
// LinkedIn profile, and how a failure of each reads. The profile comes back as plain CV
// text, kept in a File in place of a PDF so the draft and the carry hold it the same way;
// the account stores it as text.

import { api, ApiError } from './api.js';
import type { OnboardingParse } from './types';

const PROFILE_FILE_NAME = 'LinkedIn profile.txt';
const IMPORT_FALLBACK = "We couldn't import that profile. Upload your CV as a PDF instead.";

export const isPdf = (f: File): boolean => f.type === 'application/pdf' || f.name.toLowerCase().endsWith('.pdf');

/** What a failed PDF read tells the visitor: the limits as the server worded them, else
 *  that the file did not read. */
export function cvFailure(e: unknown): string {
  return e instanceof ApiError && (e.status === 429 || e.status === 413)
    ? e.message
    : "We couldn't read that file. Try a PDF with selectable text.";
}

/** Whether a kept CV is a LinkedIn import's text rather than a PDF. */
export const isProfileText = (f: Blob): boolean => f.type.startsWith('text/plain');

/** Read the public profile at `url`: the read, and its text as the file to keep. */
export async function importLinkedIn(url: string): Promise<{ file: File; parse: OnboardingParse }> {
  const { cv_text, ...parse } = await api.onboardingParseLinkedIn(url);
  return { file: new File([cv_text], PROFILE_FILE_NAME, { type: 'text/plain' }), parse };
}

/** What a failed import tells the visitor. The server words each refusal (a bad link, a
 *  private profile, LinkedIn not answering); a proxy error page or the import being off
 *  reads as the plain fallback. */
export function importFailure(e: unknown): string {
  if (!(e instanceof ApiError) || e.status === 501) return IMPORT_FALLBACK;
  // The daily limit reads as its own message even when the gateway's 429 carries no JSON.
  return e.status === 429 || typeof e.body?.error === 'string' ? e.message : IMPORT_FALLBACK;
}
