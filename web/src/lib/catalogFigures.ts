// How a page states the catalogue's size: the live figure from the published snapshot
// when the server load could read it, a static fallback when it could not.
//
// The fallbacks are rounded DOWN from the last measured totals: the catalogue does not
// only grow (postings close and are deduplicated away), so a fallback rounded up would
// eventually overstate a count the API can no longer back.
export const CATALOG_FALLBACK = {
  jobs: '8.2M+',
  companies: '1M+',
  sources: '450+',
  atsPlatforms: '180+',
} as const;

// Rounded down for the same reason: "+" reads as "at least", so 1,172,325 is "1.1M+",
// never "1.2M+".
const compactFormat = new Intl.NumberFormat('en', {
  notation: 'compact',
  maximumFractionDigits: 1,
  roundingMode: 'floor',
});

/** A live count in compact form (2,939,967 → "2.9M+"), or the fallback when the count is
 *  null — not measured, which is never the same thing as zero. */
export function compactFigure(n: number | null | undefined, fallback: string): string {
  return n == null ? fallback : `${compactFormat.format(n)}+`;
}
