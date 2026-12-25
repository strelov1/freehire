import type { FacetOption } from './facets';
import { queryLength } from './profileFilters';
import { MAX_TITLE_LENGTH } from './profileLimits';
import type { ApiSuggestion } from './types';

/** A ceiling on the characters `titles` add to the profile alert's URL-encoded query: each
 *  title's queryLength, its `title:"…"` wrapper (14) and the OR joining it to the one before
 *  (4). Mirrors the server's titlesQueryLen (internal/identity/userprofile/titles.go). */
export function titlesQueryLength(titles: readonly string[]): number {
  return titles.reduce((n, title, i) => n + (i > 0 ? 18 : 14) + queryLength(title), 0);
}

/** A title as the server stores it (userprofile.NormalizeTitles): its double quotes, the
 *  title search's own syntax, dropped and its whitespace folded. */
export function normalizeTitle(raw: string): string {
  return raw.replaceAll('"', ' ').split(/\s+/).filter(Boolean).join(' ');
}

/** A title's length as the server counts it: in code points, so a character outside the
 *  Basic Multilingual Plane is one, not the two UTF-16 units `length` sees. */
const titleLength = (title: string) => [...title].length;

/** What the profile's titles picker offers: the saved titles, every one whatever its length
 *  so it can always be removed, then the suggestions that name a title alone (a row that
 *  also names a company or a skill is a search, not a title), then the typed text itself
 *  from two characters on, so a title the suggestions miss can still be followed. A title
 *  already offered in any letter case is not offered again; a new one past
 *  MAX_TITLE_LENGTH is not offered at all. */
export function titleOptions(
  saved: readonly string[],
  typed: string,
  suggestions: readonly ApiSuggestion[],
): FacetOption[] {
  const out: FacetOption[] = [];
  const seen = new Set<string>();
  const add = (title: string, count?: number) => {
    const key = title.toLowerCase();
    if (!title || seen.has(key)) return;
    seen.add(key);
    out.push({ value: title, label: title, count });
  };
  const addNew = (title: string, count?: number) => {
    if (titleLength(title) <= MAX_TITLE_LENGTH) add(title, count);
  };
  for (const title of saved) add(title);
  for (const row of suggestions) {
    if (row.parts.length === 1 && row.parts[0]?.kind === 'title') addNew(normalizeTitle(row.text), row.jobs);
  }
  const own = normalizeTitle(typed);
  if (titleLength(own) >= 2) addNew(own);
  return out;
}
