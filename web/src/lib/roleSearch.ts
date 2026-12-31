// The matching of the specialization pickers: the profile's Roles and the job filter's pane.
// They list the specializations postings are filed under, and people type the title they hold,
// so the match is by the labels and aliases every facet picker shares and, on the profile, by
// the title dictionary that files postings (GET /dictionary/title), which also reads a title
// no label or alias spells.
import type { FacetOption } from './facets';
import { matchTier } from './facetOptions';
import type { components } from './generated/api';

export type TitleReading = components['schemas']['TitleReading'];

// A typo on a short word is mostly noise in a list of job areas: "cpo" sits one edit from
// cfo, coo and cpu. A word shorter than this must be spelled for a typo match to count.
const TYPO_MIN_WORD = 5;

/** The specializations to offer for `query`, best first. The one the title dictionary files
 *  the typed title under leads, then the ones the query names, by tier. A match inside a word
 *  or a typo away is offered only when nothing is named, and a typo only when its short words
 *  are spelled: beside a real match both are noise ("it" is inside "security", "teacher" is a
 *  few edits from words of eighteen other specializations). */
export function rankRoleMatches(
  options: readonly FacetOption[],
  query: string,
  aliases: Record<string, readonly string[]>,
  reading?: TitleReading | null,
): FacetOption[] {
  const q = query.trim().toLowerCase();
  if (q === '') return [...options];
  const read = reading?.category ? options.find((o) => o.value === reading.category) : undefined;
  const tiered = options.map((o) => ({ o, t: matchTier(o, q, aliases) })).filter(({ t }) => t >= 0);
  const strong = tiered.filter(({ t }) => t < 3);
  const shortWords = q.split(/\s+/).filter((w) => w.length < TYPO_MIN_WORD);
  const spelled = (o: FacetOption) => {
    const words = [o.label, ...(aliases[o.value] ?? [])].flatMap((n) => n.toLowerCase().split(/\s+/));
    return shortWords.every((w) => words.some((word) => word.includes(w)));
  };
  const kept = read || strong.length > 0 ? strong : tiered.filter(({ o }) => spelled(o));
  const ranked = kept.sort((a, b) => a.t - b.t).map(({ o }) => o);
  return read ? [read, ...ranked.filter((o) => o.value !== read.value)] : ranked;
}
