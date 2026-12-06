import { api } from './api.js';
import { track } from './analytics';
import { beginCheckoutTracking, cancelCheckoutTracking } from './purchaseTracking';

/** The tab's session storage, or null where there is none or the browser refuses access:
 *  with storage blocked, merely reading `sessionStorage` throws a SecurityError. */
function checkoutStore(): Storage | null {
  try {
    return typeof sessionStorage === 'undefined' ? null : sessionStorage;
  } catch {
    return null;
  }
}

/** Arm the purchase attribution for the account the server says is signed in, or clear a
 *  stale marker when there is none. Never throws: this is analytics, and it must not stand in the way of
 *  the payment that follows. */
async function armCheckout(priceID: string | undefined): Promise<void> {
  // Intent, recorded before the answer: this is the step between reaching the plan page
  // and paying, and it is the only one that says a visitor meant to buy. A failure to
  // create the session is then visible as intent without a purchase rather than as
  // nothing at all.
  track('checkout_start', { price_id: priceID ?? 'default' });
  const store = checkoutStore();
  if (!store) return;
  try {
    // The account comes from the server, not the page: the cookie this checkout is paid with
    // may belong to an account another tab signed in to since this page loaded. Signed out,
    // the read throws and the marker is cleared below.
    const [user, attempts] = await Promise.all([api.me(), api.billingAttempts()]);
    // An earlier checkout's marker must not outlive this attempt.
    cancelCheckoutTracking(store);
    beginCheckoutTracking(
      user.id,
      attempts.map((a) => a.id),
      store,
    );
  } catch {
    cancelCheckoutTracking(store);
  }
}

/** Create the provider's hosted checkout session for a price and return its URL. Records
 *  the intent and arms the purchase attribution first; when the session cannot be created
 *  the attribution is disarmed and the error rethrown for the caller to word. */
export async function startCheckout(priceID: string): Promise<string> {
  await armCheckout(priceID);
  try {
    const { url } = await api.billingCheckout(priceID);
    return url;
  } catch (error) {
    const store = checkoutStore();
    if (store) cancelCheckoutTracking(store);
    throw error;
  }
}

/** startCheckout, then send the browser to the provider. */
export async function openCheckout(priceID: string): Promise<void> {
  window.location.href = await startCheckout(priceID);
}
