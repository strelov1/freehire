// The screen-specific half of a URL-synced state (see urlSynced.svelte.ts), kept free of
// SvelteKit imports so plain unit tests can load it.

/** Translates the model to/from URL query params — the only screen-specific part. */
export interface UrlCodec<T> {
  parse: (params: URLSearchParams) => T;
  serialize: (value: T) => URLSearchParams;
}

/** Whether the URL already holds `value`: what the codec reads from the URL equals it.
 *  Compared as values, not query strings, so what a codec does not read (`utm_*` on a link
 *  from an agent, `page`) and how the URL spells a filter (param order, repeated or
 *  comma-joined facets) are not a change; a false change re-seeds `applied` and makes the
 *  list fetch the page it was server-rendered with. Not via `serialize`, which can drop
 *  what `parse` read (an event kind that moves into the path). */
export function inSync<T>(codec: UrlCodec<T>, current: URLSearchParams, value: T): boolean {
  return sameValue(codec.parse(current), value);
}

/** Deep equality for plain filter models; object key order does not matter. */
function sameValue(a: unknown, b: unknown): boolean {
  if (Object.is(a, b)) return true;
  if (typeof a !== 'object' || typeof b !== 'object' || a === null || b === null) return false;
  if (Array.isArray(a) !== Array.isArray(b)) return false;
  const ka = Object.keys(a);
  const kb = Object.keys(b);
  if (ka.length !== kb.length) return false;
  return ka.every(
    (k) =>
      Object.prototype.hasOwnProperty.call(b, k) &&
      sameValue((a as Record<string, unknown>)[k], (b as Record<string, unknown>)[k]),
  );
}
