import { fromForeignCodeOnly, installErrorListeners } from '#lib/errorTelemetry.js';
import { webErrorTelemetry as telemetry } from '#lib/webErrorTelemetry.js';
import { startTrackersIfAllowed } from '#lib/trackers.js';
import { claimModuleReload, claimModuleReport } from '#lib/moduleReload.js';
import { isModuleLoadFailure, isUnparsedModule } from '#lib/transientNoise.js';
import type { HandleClientError } from '@sveltejs/kit/hooks';

// Non-essential trackers (PostHog + Google Analytics) are gated on cookie consent:
// this starts them at boot only for visitors who are not consent-required or who
// have already granted consent. Consent-required visitors with no choice start
// nothing until they Accept in the banner (which calls startTrackers itself).
// Still env-gated end to end — inert when PUBLIC_POSTHOG_KEY is absent.
startTrackersIfAllowed();

// Reports uncaught client-side errors to the OTLP endpoint; inert without one.
if (telemetry) {
  installErrorListeners(window, telemetry);
  // The SDK flushes on document hide too; pagehide covers navigation/bfcache.
  window.addEventListener('pagehide', () => {
    void telemetry?.flush();
  });
}
/** Reports a client error. Every call here ends on the error page, so the visitor gets a
 *  code to quote (shown by +error.svelte, sent as `error.id`). A failed module load usually
 *  means stale cached markup or chunks (a chunk that arrived truncated and did not parse
 *  counts too, see isUnparsedModule), so the page reloads once (claimModuleReload stops a
 *  loop) without a report; only a failure the reload did not cure is reported, even though
 *  it reads as transient noise, and only once per URL per window (claimModuleReport): a
 *  client reopening the same broken page would otherwise report it on every load. Reporting
 *  the first failure as well turned every headless client whose chunk requests fail into
 *  one error per page view. A stack the foreign-code filter rejects is not reported: an
 *  extension wrapping appendChild throws inside our hydration, which lands here rather than
 *  on the window listeners. */
export const handleError: HandleClientError = ({ error, kind }) => {
  const id = Math.random().toString(36).slice(2, 10); // a lookup code, not a secret
  const moduleLoad = isModuleLoadFailure(error) || isUnparsedModule(error);
  if (moduleLoad) {
    const store = sessionStorageOrUndefined();
    if (claimModuleReload(store, location.href, Date.now())) {
      location.reload();
      return { id };
    }
    if (!claimModuleReport(store, location.href, Date.now())) return { id };
  }
  if (!fromForeignCodeOnly(error)) {
    telemetry?.capture(error, { errorId: id, reportNoise: moduleLoad, kitError: kind !== 'unknown' });
  }
  return { id };
};

/** This tab's sessionStorage, or undefined where merely reading it throws. */
function sessionStorageOrUndefined(): Storage | undefined {
  try {
    return window.sessionStorage;
  } catch {
    return undefined; // access itself throws when storage is blocked
  }
}
