// The one way to the browser's storage; eslint refuses the bare names everywhere else.
//
// Undefined where there is none: on the server, and in a browser that blocks site data. There
// merely reading `localStorage` throws a SecurityError, and `typeof localStorage` reads it too, so
// that check guards nothing outside a `try`. One such read in the root layout left the job list
// empty for everyone who blocks cookies.
//
// A write can still throw (a full quota), so callers keep their own `try` around it. No SvelteKit
// import, so the plain-Node unit tests can load whatever uses this.

export function localStore(): Storage | undefined {
  try {
    return globalThis.localStorage;
  } catch {
    return undefined;
  }
}

export function sessionStore(): Storage | undefined {
  try {
    return globalThis.sessionStorage;
  } catch {
    return undefined;
  }
}
