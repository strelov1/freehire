// The screen-specific half of a URL-synced state (see urlSynced.svelte.ts), kept free of
// SvelteKit imports so plain unit tests can load it.

/** Translates the model to/from URL query params — the only screen-specific part. */
export interface UrlCodec<T> {
  parse: (params: URLSearchParams) => T;
  serialize: (value: T) => URLSearchParams;
}

/** Whether the URL already holds `value`. Campaign tags (`utm_*`, on links from agents and
 *  emails) are left out of the comparison: they are not filters, and treating them as a
 *  change re-seeds `applied` and makes the list fetch the page it was server-rendered
 *  with. Everything else is compared raw, because a codec's `serialize` can drop what
 *  `parse` read (an event kind that moves into the path), so a parse round-trip would
 *  call a real change equal. */
export function inSync<T>(codec: UrlCodec<T>, current: URLSearchParams, value: T): boolean {
  const filters = new URLSearchParams([...current].filter(([key]) => !key.startsWith('utm_')));
  return filters.toString() === codec.serialize(value).toString();
}
