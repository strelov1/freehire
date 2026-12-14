// The screen-specific half of a URL-synced state (see urlSynced.svelte.ts), kept free of
// SvelteKit imports so plain unit tests can load it.

/** Translates the model to/from URL query params — the only screen-specific part. */
export interface UrlCodec<T> {
  parse: (params: URLSearchParams) => T;
  serialize: (value: T) => URLSearchParams;
}

/** Whether the URL already holds `value`. Compares what the codec reads from the URL, not
 *  the raw query: a param the codec does not own (`utm_source` on a link from an agent,
 *  `page`) is not a filter change, and treating it as one re-seeds `applied` and makes the
 *  list fetch the page it was just server-rendered with. */
export function inSync<T>(codec: UrlCodec<T>, current: URLSearchParams, value: T): boolean {
  return codec.serialize(codec.parse(current)).toString() === codec.serialize(value).toString();
}
