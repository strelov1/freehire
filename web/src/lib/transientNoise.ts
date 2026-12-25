// What must never be reported as an error, because reporting it costs a real error its place.
//
// The rule was measured against a quota, when this deployment ran Sentry's free
// tier — 5 000 errors a month for the whole organisation — and both the browser and the
// SSR process reported into the same project. Measured over 2026-08-29..09-16, 5 044 events
// were accepted and a further 2 419 were rejected with `error_usage_exceeded`: the month's
// allowance ran out on the 14th and every fault after it, including a production outage on
// the 15th, was thrown away at the door. An empty issue list then reads as "nothing broke",
// which is the one thing an error tracker must never say when it is simply switched off.
//
// ~70% of what was accepted was a single shape: an upstream request that did not answer in
// time, one event per visitor per page, arriving in the thousands exactly when the site is
// already known to be struggling. None of those events is actionable on its own — they
// carry no stack we can act on, only the fact that the backend was slow, which the host's
// own latency metrics already say more precisely and without a per-request cost.
//
// The rule this module encodes: report a DEFECT, not a CONDITION. A condition is
// transport, timing, cancellation, or a browser holding markup a deploy has replaced —
// all of them observable elsewhere (nginx, the uptime check, the release log) and none of
// them fixed by reading a thousand copies. A defect is anything that would still be wrong
// if the network were perfect.
//
// Self-contained on purpose, for the reason themeStorage.ts records for itself: it
// duck-types the error rather than importing ApiError from #lib/api, so the unit test runs
// in the plain-Node vitest env and the filter cannot drag the API client into either hook's
// startup path.

/** Two statuses, reached two different ways — and they are listed apart because saying
 *  "both" about them was wrong in both directions:
 *
 *  - **504** is ours. Nothing answers with it; `#lib/api`'s `call()` MINTS it when its own
 *    SSR read timeout fires (api.ts, `AbortSignal.timeout`). It is not in the Go handler's
 *    vocabulary at all.
 *  - **499** is the API's. `internal/api/handler/errors.go` names it
 *    (`statusClientClosedRequest`) for a visitor who navigated away mid-request, and it
 *    arrives here on a real response through `toApiError`. */
const TRANSIENT_API_STATUS = new Set([499, 504]);

/** A 503 is noise only with one of these messages: the API's words for a search engine that
 *  is busy or stalled (`classify` for `search.ErrBusy`, and the search handler's timeout in
 *  `internal/api/handler/search.go`). One short stall would otherwise be one report per
 *  visitor per page. The API answers 503 for many other things too — a Postgres read that
 *  failed in the session check, a deployment wired without search, a plan it cannot verify —
 *  and `classify` reports none of them, so the web report is their only signal. Hence the
 *  status alone is not enough here. */
const SEARCH_BUSY_MESSAGES = new Set(['search is busy, try again shortly', 'search temporarily unavailable']);

/** The module-load wording of TRANSIENT_MESSAGES: each browser's words for "a JS chunk did
 *  not load". It stays noise for the window listeners (a tab left open across a deploy), but
 *  when SvelteKit's handleError sees it the visitor is already looking at the error page, so
 *  hooks.client.ts reports it and reloads once (see moduleReload.ts). Dropping it there left
 *  an iPhone stuck on a 500 for /jobs/swipe on 2026-11-08 with nothing in telemetry. */
const MODULE_LOAD_MESSAGES = ['dynamically imported module', 'importing a module script failed'] as const;

/** Message fragments, matched lowercased. Most are one browser's or runtime's wording for a
 *  condition another browser words differently — that variety is why this is a list rather
 *  than a predicate. The abort fragments are the exception and are there for a different
 *  reason: they catch the same condition `TRANSIENT_NAMES` catches by class name, for an
 *  error that reached us with its name flattened into its text. */
const TRANSIENT_MESSAGES = [
  // Transport. Chrome says "Failed to fetch", Safari "Load failed", Firefox
  // "NetworkError when attempting to fetch resource", undici (the SSR fetch) "fetch
  // failed". A systemic version of this is an outage, and an outage is not discovered by
  // reading error reports.
  'failed to fetch',
  'load failed',
  'network error',
  'networkerror',
  'fetch failed',
  // A tab open across a deploy still names `_app/immutable` chunks the release has
  // deleted. `+layout.svelte` already turns the next navigation into a full page load once
  // the version poll notices (see the `updated.current` guard there); what reaches here is
  // the residue that raced the poll. When it breaks the page itself, hooks.client.ts
  // reports it anyway (isModuleLoadFailure below).
  ...MODULE_LOAD_MESSAGES,
  // Cancellation. The suggestion box aborts its own in-flight requests on every settled
  // keystroke by design (FREEHIRE-WEB-1R), and a visitor leaving a page aborts the rest.
  //
  // The first is Chrome's wording for a bare `AbortController.abort()`; the second is the
  // DOMException's own default text. Both name the condition TRANSIENT_NAMES already
  // catches by class — they are here for the error that arrives with its class flattened
  // into its message, which is how a rejected promise re-thrown as `new Error(String(err))`
  // reaches a reporter. 'aborterror' is the same case, one step further: the class name
  // alone, in the text. It is a substring match, so it would also drop a defect whose
  // message merely QUOTES an AbortError — accepted, because such a message is describing a
  // cancellation either way.
  'signal is aborted without reason',
  'the operation was aborted',
  'aborterror',
] as const;

/** Error class names that are a condition whatever they carry.
 *
 *  `TimeoutError` is not speculative: it is what `AbortSignal.timeout()` rejects with, and
 *  `#lib/api`'s `call()` gives every SSR read one of those. The 504 above is what that
 *  becomes once `call()` has translated it; this catches the same timeout on any path that
 *  has NOT been through the translation — a `fetch` a component made with its own timeout
 *  signal, which no ApiError ever wraps. */
const TRANSIENT_NAMES = new Set(['AbortError', 'TimeoutError']);

/**
 * True when this failure is a transient condition rather than a defect, and so must be
 * dropped before it is billed against the month's allowance.
 *
 * Takes `unknown` because it is called with whatever was thrown: a real Error, our
 * ApiError, a DOMException, or — for a rejected promise with no reason — something with
 * no shape at all. Anything it cannot read is reported, because the failure mode to avoid
 * is silence, not noise.
 */
export function isTransientNoise(err: unknown): boolean {
  if (err == null || typeof err !== 'object') return false;
  const e = err as { name?: unknown; message?: unknown; status?: unknown };

  if (typeof e.name === 'string' && TRANSIENT_NAMES.has(e.name)) return true;

  // `status` is only consulted for our own ApiError: a bare 504 on some other object is
  // not evidence of anything, and reading it would be a filter keyed on a field name
  // rather than on what raised it.
  if (e.name === 'ApiError' && typeof e.status === 'number' && TRANSIENT_API_STATUS.has(e.status)) {
    return true;
  }
  if (isSearchBusy(err)) return true;
  if (isUnparsedModule(err)) return true;

  if (typeof e.message !== 'string') return false;
  const message = e.message.toLowerCase();
  return TRANSIENT_MESSAGES.some((fragment) => message.includes(fragment));
}

/** True when this failure is the API's 503 for a busy or stalled search engine. */
export function isSearchBusy(err: unknown): boolean {
  if (err == null || typeof err !== 'object') return false;
  const e = err as { name?: unknown; message?: unknown; status?: unknown };
  return (
    e.name === 'ApiError' && e.status === 503 && typeof e.message === 'string' && SEARCH_BUSY_MESSAGES.has(e.message)
  );
}

/** What a search-backed SSR page answers when the API reported search busy
 *  (`throwSearchPageError` in #lib/server/api). Shared so the page and the filter cannot
 *  drift apart. */
export const SEARCH_BUSY_PAGE_MESSAGE = 'Job search is busy. Reload this page in a moment.';

/** What a page answers when the API did not answer within the SSR deadline
 *  (`rethrowUpstream` in #lib/server/upstream). Shared for the same reason. */
export const DEADLINE_PAGE_MESSAGE = 'Gateway timeout';

/** True when this is the page-level error a route renders for a busy search engine or an API
 *  past the SSR deadline. `isTransientNoise` drops the ApiError it came from, but the route
 *  rethrows it as SvelteKit's own `{ status, message }`, which reaches handleError as a kit
 *  error rather than an ApiError, so one stall was still one report per visitor per page. */
export function isTransientPage(err: unknown): boolean {
  if (err == null || typeof err !== 'object') return false;
  const e = err as { message?: unknown; status?: unknown };
  return (
    (e.status === 503 && e.message === SEARCH_BUSY_PAGE_MESSAGE) ||
    (e.status === 504 && e.message === DEADLINE_PAGE_MESSAGE)
  );
}

/** True when this failure is a browser's report that a JS module (chunk) did not load. */
export function isModuleLoadFailure(err: unknown): boolean {
  if (err == null || typeof err !== 'object') return false;
  const message = (err as { message?: unknown }).message;
  if (typeof message !== 'string') return false;
  const lower = message.toLowerCase();
  return MODULE_LOAD_MESSAGES.some((fragment) => lower.includes(fragment));
}

/** True when a JS chunk arrived but did not link: a frameless SyntaxError. Every chunk we
 *  ship parses and exports what its importers ask for (the e2e run loads them all), so a
 *  module that fails either here was altered on the way — a proxy or a flaky link truncating
 *  the response. Chrome rejects the import with "Unexpected end of input" (or "Invalid or
 *  unexpected token" when the cut lands inside a string, or "does not provide an export named"
 *  when the trailing export statement is what went missing) and a stack of the message alone.
 *  On 2026-12-19 and again on 2026-12-21 a distributed crawler hit that on the job pages it
 *  opened, one report per page view. It is the same condition as a chunk that did not load:
 *  noise for the window listeners, and in handleError the same once-only reload and report.
 *  A parse error with frames, or a missing export after a deploy, is not this and still
 *  reports. */
export function isUnparsedModule(err: unknown): boolean {
  if (!(err instanceof Error) || err.name !== 'SyntaxError' || typeof err.stack !== 'string') return false;
  return err.stack.trim() === `SyntaxError: ${err.message}`;
}
