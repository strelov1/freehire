import "@typespec/http";

using Http;

namespace Freehire;

/** What to buy, and the page the purchase was started on. */
model BillingCheckoutRequest {
  /** A price ID from `GET /api/v1/plans`. Omitted: the default Pro price. */
  price?: string;

  /** The site path the checkout was opened on, e.g. `/pricing`. Stored on the checkout session for attribution when it is 1–200 characters of `A-Z a-z 0-9 / _ . : -`; any other value is omitted and the checkout still succeeds. */
  source?: string;

  /** The site path visited before `source`, or the referring host. Same rule as `source`: stored when it is 1–200 characters of `A-Z a-z 0-9 / _ . : -`, otherwise omitted without failing the checkout. */
  from?: string;
}

/** The checkout link and which offer was applied to it. */
model BillingCheckout {
  url: string;

  /** The discount actually applied, 0 when none. */
  discount_percent: int64;

  /** The label of the applied discount, empty when none. */
  discount_source: string;
}

model BillingUrl {
  url: string;
}

/** One charge attempt, including retries of the same payment. */
model BillingPaymentAttempt {
  id: string;
  date: utcDateTime;
  /** Amount in the currency's smallest unit. */
  amount_cents: int64;
  amount_refunded_cents: int64;
  currency: string;
  /** `succeeded`, `failed`, `pending`, `refunded`, or `partially_refunded`. */
  status: string;
  /** A safe display key; provider diagnostics and risk scores are never returned. */
  reason?: string;
  card_brand?: string;
  card_last4?: string;
  card_funding?: string;
  wallet?: string;
}

model BillingAttempts {
  data: BillingPaymentAttempt[];
}

model BillingAttemptsHeaders {
  @header("Cache-Control") cacheControl: string;
  @body response: BillingAttempts;
}

/**
 * The caller's 20 most recent Stripe charge attempts, newest first, including failed
 * first purchases and retries. An account with no Stripe customer gets an empty list;
 * a provider read failure returns 503. Cookie session only.
 */
@summary("Read your recent payment attempts.")
@opExample(#{
  returnType: #{
    cacheControl: "no-store",
    response: #{
      data: #[#{
        id: "ch_example",
        date: utcDateTime.fromISO("2026-11-14T13:24:38Z"),
        amount_cents: 290,
        amount_refunded_cents: 0,
        currency: "brl",
        status: "failed",
        reason: "insufficient_funds",
        card_last4: "4242",
      }],
    },
  },
})
@tag("Billing")
@route("/billing/attempts")
@get
op getBillingAttempts(): BillingAttemptsHeaders | Problem;

model BillingInvoice {
  id: string;
  date: utcDateTime;

  /** The smallest currency unit, as the payment provider stores it. */
  amount_cents: int64;

  currency: string;
  status: string;

  /** The provider's hosted invoice, absent for a draft. */
  receipt_url?: string;
}

/** What the account is paying and what has been charged, read from the provider. */
model BillingOverview {
  status: string;
  amount_cents: int64;
  currency: string;
  interval: string;

  /** Absent when the subscription is ending. */
  renews_at?: utcDateTime;

  /** Set when the subscriber has cancelled. */
  ends_at?: utcDateTime;

  invoices: BillingInvoice[];
  multiple_subscriptions?: boolean;
}

model BillingStoreSync {
  /** `synced` or `no_subscription`. */
  status: string;
}

/** Opens a checkout for the price. For an account that already pays, it instead switches the subscription to that price at once and charges the prorated difference, which is why this is a POST: a link on another site carries the session cookie, a POST from that site does not. 404 when checkout is unconfigured or the price is not offered. Cookie session only. */
@opExample(#{ parameters: #{ body: #{ price: "price_123", source: "/pricing" } } })
@tag("Billing")
@route("/billing/checkout")
@post
op createBillingCheckout(@body body: BillingCheckoutRequest): Data<BillingCheckout> | Problem;

/** 404 when there is no subscription to manage. Cookie session only. */
@tag("Billing")
@route("/billing/manage")
@get
op getBillingManage(): Data<BillingUrl> | Problem;

/** 404 when the account has no subscription. Cookie session only. */
@tag("Billing")
@route("/billing/subscription")
@get
op getBillingSubscription(): Data<BillingOverview> | Problem;

// 503 when the store provider cannot be reached. Cookie session only.
/**
 * For a mobile client that has just completed an App Store or Google Play purchase. The
 * purchase finishes on the device before the provider’s webhook reaches us, and if that
 * delivery is lost the provider stops retrying after 80 minutes — so without this route a
 * paid subscriber can be left looking at a paywall. It names nobody: the account is the
 * session’s, and a user id in the request is ignored. Absent entirely where the store
 * provider is unconfigured. `status` is `synced` when the plan was written, or
 * `no_subscription` when RevenueCat holds nothing for this account; a 503 means the
 * provider could not be reached and the hourly reconciler will finish the job.
 */
@summary("Re-read your own store subscription now.")
@opExample(#{
  returnType: #{
    data: #{
      status: "synced",
    },
  },
})
@tag("Billing")
@route("/billing/revenuecat/sync")
@post
op syncBillingStore(): Data<BillingStoreSync> | Problem;
