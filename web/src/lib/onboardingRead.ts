// The onboarding's two ways to read a CV in, apart from the page: a PDF, and a public
// LinkedIn profile, and how a failure of each reads. The profile comes back as plain CV
// text, kept in a File in place of a PDF so the draft and the carry hold it the same way;
// the account stores it as text.

import { api, ApiError } from './api.js';
import { countryLabel } from './facets.js';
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

/** Read a PDF CV: the read, and the file itself to keep. */
export async function readPdf(file: File): Promise<{ file: File; parse: OnboardingParse }> {
  return { file, parse: await api.onboardingParseCv(file) };
}

/** What the account stores for a kept CV: a LinkedIn import as its text, a PDF as is. */
export async function resumeBody(f: File): Promise<File | string> {
  return isProfileText(f) ? f.text() : f;
}

/** The heading over a finished read, naming what was read and whose it was. */
export function readTitle(kept: Blob | null, firstName: string | undefined): string {
  const what = kept !== null && isProfileText(kept) ? 'LinkedIn profile' : 'CV';
  return firstName ? `Read ${firstName}'s ${what}` : `Read your ${what}`;
}

/** The line under that heading: the headline and country the read found. */
export function readLine(parse: OnboardingParse | null): string | undefined {
  if (!parse) return undefined;
  if (!parse.structured_available) return 'We read your skills and level; the rest of the CV did not come through.';
  return (
    [parse.headline, parse.country ? countryLabel(parse.country) : ''].filter(Boolean).join('\u00a0· ') || undefined
  );
}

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
