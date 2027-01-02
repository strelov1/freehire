import type { Certification } from '#lib/api-types.js';

// How many one page asks about: a course names a few, while an address can name any number.
const MAX_ASKED = 8;

/** The names of the certifications a page shows, by slug. One that has no page, or cannot
 *  be read, is left out: the caller falls back to its own label. */
export async function certificationNames(
  api: { getCertification: (slug: string) => Promise<Pick<Certification, 'name'>> },
  slugs: readonly string[],
): Promise<Record<string, string>> {
  const asked = slugs.slice(0, MAX_ASKED);
  const answers = await Promise.allSettled(asked.map((slug) => api.getCertification(slug)));
  return Object.fromEntries(
    answers.flatMap((answer, i) => (answer.status === 'fulfilled' ? [[asked[i], answer.value.name]] : [])),
  );
}
