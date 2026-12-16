import type { FacetOption } from './facets';
import { MAX_TITLE_LENGTH } from './profileLimits';
import type { ApiSuggestion } from './types';

/** A title as the server stores it (userprofile.NormalizeTitles): its double quotes, the
 *  title search's own syntax, dropped and its whitespace folded. */
export function normalizeTitle(raw: string): string {
  return raw.replaceAll('"', ' ').split(/\s+/).filter(Boolean).join(' ');
}

/** What the profile's titles picker offers: the saved titles, then the suggestions that name
 *  a title alone (a row that also names a company or a skill is a search, not a title), then
 *  the typed text itself from two characters on, so a title the suggestions miss can still
 *  be followed. A title already offered in any letter case is not offered again. */
export function titleOptions(
  saved: readonly string[],
  typed: string,
  suggestions: readonly ApiSuggestion[],
): FacetOption[] {
  const out: FacetOption[] = [];
  const seen = new Set<string>();
  const add = (title: string, count?: number) => {
    const key = title.toLowerCase();
    if (!title || title.length > MAX_TITLE_LENGTH || seen.has(key)) return;
    seen.add(key);
    out.push({ value: title, label: title, count });
  };
  for (const title of saved) add(title);
  for (const row of suggestions) {
    if (row.parts.length === 1 && row.parts[0]?.kind === 'title') add(normalizeTitle(row.text), row.jobs);
  }
  const own = normalizeTitle(typed);
  if (own.length >= 2) add(own);
  return out;
}
