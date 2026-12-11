// The onboarding's two ways to read a CV in, apart from the page: a PDF, and CV text pasted
// into the start field, and how a failed read reads. Pasted text is kept in a File in place
// of a PDF so the draft and the carry hold it the same way; the account stores it as text.

import { api, ApiError } from './api.js';
import { countryLabel } from './facets.js';
import type { Interpretation, OnboardingParse } from './types';

const PASTED_FILE_NAME = 'CV.txt';

export const isPdf = (f: File): boolean => f.type === 'application/pdf' || f.name.toLowerCase().endsWith('.pdf');

/** What a failed read tells the visitor: the limits as the server worded them, else that
 *  the CV did not read. */
export function cvFailure(e: unknown, pasted = false): string {
  if (e instanceof ApiError && (e.status === 429 || e.status === 413)) return e.message;
  return pasted
    ? "We couldn't read that as a CV. Paste the whole CV, or drop it as a PDF."
    : "We couldn't read that file. Try a PDF with selectable text.";
}

/** Read a PDF CV: the read, and the file itself to keep. */
export async function readPdf(file: File): Promise<{ file: File; parse: OnboardingParse }> {
  return { file, parse: await api.onboardingParseCv(file) };
}

/** Read pasted CV text: the read, and the text as the file to keep. */
export async function readPasted(text: string): Promise<{ file: File; parse: OnboardingParse }> {
  return {
    file: new File([text], PASTED_FILE_NAME, { type: 'text/plain' }),
    parse: await api.onboardingParseCv(text),
  };
}

/** What the account stores for a kept CV: pasted text as its text, a PDF as is. */
export async function resumeBody(f: File): Promise<File | string> {
  return f.type.startsWith('text/plain') ? f.text() : f;
}

/** The panel's greeting over a read CV. */
export function readTitle(parse: OnboardingParse | null): string {
  if (!parse) return 'Here’s what we understood';
  return parse.first_name ? `Hi ${parse.first_name} — here’s what we read` : 'Here’s what we read';
}

/** The line under it: the headline and country the read found. */
export function readLine(parse: OnboardingParse | null): string | undefined {
  if (!parse) return undefined;
  if (!parse.structured_available) return 'We read your skills and level; the rest of the CV did not come through.';
  return [parse.headline, parse.country ? countryLabel(parse.country) : ''].filter(Boolean).join(' · ') || undefined;
}

/** A phrase the interpreter could place nothing from. */
class PhraseNotUnderstood extends Error {}

/** Read a search phrase ("senior Go, remote EU, 120k+") as the panel's first answers. */
export async function readPhrase(text: string): Promise<Interpretation> {
  const result = await api.interpretSearch(text);
  if (result.empty) throw new PhraseNotUnderstood();
  return result;
}

/** What a phrase that did not turn into a search tells the visitor. */
export function phraseFailure(e: unknown): string {
  if (e instanceof PhraseNotUnderstood) {
    return 'We couldn’t turn that into a search. Name a role, a skill or a place — or paste your CV.';
  }
  if (e instanceof ApiError && e.status === 429) {
    return 'You’ve described a lot of searches this hour. Drop your CV as a PDF, or try again later.';
  }
  return 'That didn’t go through. Try again, or drop your CV as a PDF.';
}
