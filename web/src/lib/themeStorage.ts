// The theme's browser-storage IO, split out of theme.svelte.ts so it can be tested.
//
// No SvelteKit import, so the unit test runs in the plain-Node vitest env. The store
// beside it cannot be exercised there at all: its `$state` field needs a Svelte runtime
// the env does not provide (see paginated.svelte.test.ts).

import { localStore } from './browserStorage';

export const THEME_KEY = 'hire.theme';

export type ThemeMode = 'light' | 'dark';

/** The stored mode, or `light` when none is recorded or storage is unreachable.
 *  Never throws. */
export function readStoredTheme(): ThemeMode {
  try {
    return localStore()?.getItem(THEME_KEY) === 'dark' ? 'dark' : 'light';
  } catch {
    return 'light';
  }
}

/** Persist the mode. A no-op when storage is unreachable — the choice then lasts for
 *  this page only. Never throws. */
export function writeStoredTheme(mode: ThemeMode): void {
  try {
    localStore()?.setItem(THEME_KEY, mode);
  } catch {
    // best-effort: private mode / quota / denied storage
  }
}
