// One automatic reload when a JS module fails to load and SvelteKit is about to show the
// error page. A browser holding stale cached markup or chunks usually recovers on a fresh
// load; a chunk that is really missing would not, so the reload is allowed once per URL per
// window and the error page stays after that instead of a reload loop. The failure the
// reload did not cure is reported once per URL per window too: every page load starts a
// fresh telemetry deduplicator, so a client reopening the same broken page reported it on
// every load.
//
// Takes the storage as a parameter so the guard is testable without a browser; the caller
// passes sessionStorage, which is per tab and gone when the tab closes.

const RELOAD_KEY = 'freehire:module-reload';
const REPORT_KEY = 'freehire:module-report';
const WINDOW_MS = 5 * 60_000;

type Store = Pick<Storage, 'getItem' | 'setItem'>;

/** True (and recorded) when this URL has not been auto-reloaded within the window. */
export function claimModuleReload(store: Store | undefined, href: string, now: number): boolean {
  // Storage blocked or full (Safari private mode): without a guard, never reload.
  return claim(store, RELOAD_KEY, href, now) ?? false;
}

/** True (and recorded) when this URL's uncured module-load failure has not been reported
 *  within the window. Without working storage it reports: the in-memory deduplicator
 *  still bounds one page load, and a lost report is worse than a repeated one. */
export function claimModuleReport(store: Store | undefined, href: string, now: number): boolean {
  return claim(store, REPORT_KEY, href, now) ?? true;
}

/** Whether `href` was free under `key` (recording it), or undefined when storage fails. */
function claim(store: Store | undefined, key: string, href: string, now: number): boolean | undefined {
  if (!store) return undefined;
  try {
    const claims = readClaims(store.getItem(key), now);
    if (claims.has(href)) return false;
    claims.set(href, now);
    store.setItem(key, JSON.stringify(Object.fromEntries(claims)));
    return true;
  } catch {
    return undefined;
  }
}

function readClaims(raw: string | null, now: number): Map<string, number> {
  const claims = new Map<string, number>();
  if (!raw) return claims;
  let saved: unknown;
  try {
    saved = JSON.parse(raw);
  } catch {
    return claims;
  }
  if (typeof saved !== 'object' || saved === null) return claims;

  // Existing tabs may still have the previous single claim.
  const entries: [string, unknown][] =
    'href' in saved && 'at' in saved && typeof saved.href === 'string'
      ? [[saved.href, saved.at]]
      : Object.entries(saved);
  for (const [href, at] of entries) {
    if (typeof at === 'number' && now - at < WINDOW_MS) claims.set(href, at);
  }
  return claims;
}
