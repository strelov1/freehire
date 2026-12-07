// Cloudflare's managed challenge on API calls.
//
// The edge challenges hosting and VPN networks (the scraper fleet rents them; real people use
// them too). A browser passes it invisibly on a page load and gets a clearance cookie, but the
// cookie expires (challenge_ttl), and from then on every XHR the open page makes is answered
// 403 with `cf-mitigated: challenge`: an XHR cannot run the challenge. The page showed "Failed
// to load jobs" and the visitor thought they had been signed out. A full page load runs the
// challenge again (invisibly for a real browser) and renews the cookie, so the fix is to reload.
//
// At most one reload a minute: if the challenge keeps coming back right after a reload (a
// browser that cannot pass it), the page shows its ordinary error instead of reloading forever.

export const BEFORE_EDGE_RELOAD = 'freehire:before-edge-reload';

const RELOADED_AT_KEY = 'freehire:edge-challenge-reload';
const MIN_INTERVAL_MS = 60_000;

/** Whether a response is the edge's challenge rather than an answer from our API. */
export function isEdgeChallenge(res: Response): boolean {
  return res.status === 403 && res.headers.get('cf-mitigated') === 'challenge';
}

interface ReloadEnv {
  storage: Pick<Storage, 'getItem' | 'setItem'>;
  now: number;
  reload: () => void;
  events?: Pick<EventTarget, 'dispatchEvent'>;
}

function browserEnv(): ReloadEnv | null {
  if (typeof window === 'undefined') return null;
  try {
    return {
      storage: window.sessionStorage,
      now: Date.now(),
      reload: () => window.location.reload(),
      events: window,
    };
  } catch {
    return null; // sessionStorage refused (privacy mode): no loop guard, so no reload
  }
}

/** Reload the page so the browser passes the challenge again. Returns whether it did. */
export function reloadForChallenge(env: ReloadEnv | null = browserEnv()): boolean {
  if (!env) return false;
  try {
    const last = Number(env.storage.getItem(RELOADED_AT_KEY));
    if (last && env.now - last < MIN_INTERVAL_MS) return false;
    if (env.events?.dispatchEvent(new Event(BEFORE_EDGE_RELOAD, { cancelable: true })) === false) return false;
    env.storage.setItem(RELOADED_AT_KEY, String(env.now));
  } catch {
    return false;
  }
  env.reload();
  return true;
}
