// The profile Roles picker's matching. The picker lists the specializations postings are
// filed under, and people type the title they hold, so it asks two things: the label and
// alias matching every facet picker shares, and the title dictionary that files postings
// (GET /dictionary/title), which reads "Senior Product Manager" as Product even though no
// label or alias spells that.
import type { FacetOption } from './facets';
import { matchTier } from './facetOptions';
import type { components } from './generated/api';

export type TitleReading = components['schemas']['TitleReading'];

// A typo on a short word is mostly noise in a list of job areas: "cpo" sits one edit from
// cfo, coo and cpu. A word shorter than this must be spelled for a typo match to count.
const TYPO_MIN_WORD = 5;

/** The specializations to offer for `query`, best first. The one the title dictionary files
 *  the typed title under leads, then the label and alias matches by tier. A typo-only match
 *  is offered only when nothing better was found, and only when its short words are spelled:
 *  beside a real match it is noise ("Product Lead" one typo from production lead). */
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
