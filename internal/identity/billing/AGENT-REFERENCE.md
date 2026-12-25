# Billing conventions

## Scope

The Pro subscription: where a candidate buys it, and how the provider's record of it reaches
the SOURCE COLUMN that provider owns. Plus one more thing that is NOT a subscription: the
one-off `mode=payment` checkouts that fund a sponsored job campaign, and their refunds
(`sponsored.go`). Nothing else. What the plan then ALLOWS is
`internal/ai/plan`'s business, and the two packages never meet: `plan` reads the column
through `platform/db` and does not import this package.

`users.pro_until` still decides a plan, but since migration 0135 it is derived by the schema
and refuses assignment (428C9). It is the furthest of three sources — `pro_until_stripe`,
`pro_until_revenuecat`, `pro_until_granted` — one per origin, each with exactly one writer.
This package writes a provider's source and never the plan, which is what stops a provider
that reports "no subscription" from revoking a plan some other origin still confers.

**This is freehire.me's hosted billing and is not supported for self-hosting.** It is in the
open repository under the same licence as the rest — closing it would protect nothing, since
secrets live in the environment either way — but nothing here is built to be run by anyone
else. Without its environment variables the package reports itself disabled, its routes
answer 404, and its worker exits without opening a connection.

## Always true

- **A webhook is a SIGNAL, never a fact.** The handler does not branch on the event type,
  and there are hundreds of them. It records the delivery and then re-reads the customer's
  current subscriptions, deriving that provider's source column from that. Two reasons, both stated in
  the provider's own documentation: delivery is **not ordered**, so a renewal can arrive
  after the cancellation it superseded; and branching on event types builds a copy of the
  provider's state machine here, which is a second source of truth about money.

- **A provider answers for EVERY tier it could sell, from one read, in one write.** `reach`
  returns a per-tier value and `store` writes every column that provider owns — including
  the ones it confers nothing for. Two reads could land either side of a change and disagree,
  which is what "derived whole" prevents; two writes leave an instant where an upgrading
  subscriber holds neither tier, visible to any request landing in it on every sync. And a
  provider that only wrote the columns it had something to say about could never take back
  what it once said, which is the cancellation path — RevenueCat writes NULL to the Ultra
  column on every pass precisely because no such product exists yet.

- **The API product is a separate PRODUCT, not a third and fourth tier.** `APIPrices` /
  `APIDataPrices` confer `api_until_stripe` / `api_data_until_stripe` (migration 0184) from the
  same re-read and the same `SetStripeEntitlement`, and grant no plan tier. Checkout chooses
  within the requested price's product (`Config.checkoutFamily`): the upgrade-in-place rule
  would otherwise turn a Pro subscriber's API purchase into the loss of Pro. The billing
  section and `moreThanOneEntitling` stay Pro/Ultra-only. The API prices are read apart on
  the pricing page, so a mistyped API price id omits them alone.

- **Which tier a subscription confers is which configured price list its price is in.** No
  price id ships in the source, and a deployment naming no Ultra prices resolves nobody to
  ultra while pro and free behave exactly as before. Not metadata on the provider's price:
  that would put the tier definition in a dashboard nothing here can test, where one mis-click
  upgrades everybody.

- **The billing section describes the subscription the PLAN came from, across every tier.**
  `billedSubscription` asks each configured price list through the same `bestEntitling` the
  derivation uses and then resolves between the answers the way `plan.TierOf` resolves the
  tier — ultra while it is live, then pro. Reading only the Pro list left an Ultra subscriber
  looking at a 404; picking the furthest reach out of a merged list is the same bug wearing a
  union, since both tiers stand at once during an upgrade and the Pro one can reach further.
  When neither is live the furthest still shows: `past_due` entitles by status with its period
  already run out, and that is the state a subscriber most needs to see. It hands the chosen
  list back with the subscription, because one subscription can carry an item of each tier
  after an upgrade — then both lists answer with the same row and `priceOf` would otherwise
  read whichever item the provider listed first, putting Pro's amount under Ultra's status.
  `tierFirst` ORDERS the ids and never filters them: a price we no longer sell is still the
  price somebody is being charged.

- **What an account pays is read off its own subscriptions, never off the price list**
  (`HeldPrices`). A subscriber keeps the price they bought at, and one price can carry a fixed
  amount per currency, so `PublicPrices` says only what a new buyer pays. It covers both
  products, and it is all or nothing: the support agent matches a charge against it, and a list
  missing one price would disown a charge the account does owe. A cancelled plan is held until
  its period ends, so each entry says when it was cancelled.

- **The source column is derived whole, never adjusted.** That is what makes a repeat free, an
  out-of-order delivery harmless, and refunds, cancellations and failed cards need no code
  of their own — they are already reflected in what we re-read.

- **Record, answer 200, then apply.** The acknowledgement is a claim that the event is
  durably stored, so it is made once that is true and not before. A failure to APPLY does
  not change the response — the row stays unprocessed and `cmd/billing-sync` picks it up. A
  failure to RECORD does: the delivery goes unacknowledged so the provider retries.

- **Three statuses entitle, and `past_due` is one of them.** The provider retries a failed
  card for days before giving up. Cutting access on the first failed attempt turns a card
  that needs updating into a cancelled customer. The subscription's own period end still
  bounds it, so this can never grant time nobody bought.

- **A cancelled subscription still entitles until its period ends.** Cancelling says "do not
  renew", not "refund me". They bought that time.

- **Unless that period was never paid for: then cancelling ends it at once.** The portal
  cancels at the period's end, and an unpaid renewal invoice goes on being retried until then,
  so a customer can be charged days after cancelling. `endCancelledUnpaid` runs on every Stripe
  re-read: it voids the invoice, then ends the subscription. It leaves alone a payment that is on
  its way (`active` with an open invoice, or a void the provider refuses), because ending the
  subscription then takes the money and the access both. Only a renewal counts: with a declined
  plan change the time left is already paid for. This is the one write a re-read makes, and it
  too branches on the state, never on the event type.

- **Deleting an account ends its Stripe subscriptions first** (`EndSubscriptions`), and an
  account whose subscription cannot be ended is not deleted. Afterwards nothing here names the
  customer, and nobody has an account to cancel from. Its open checkout pages are expired before
  that, or one paid later would start a subscription nobody owns. No refund. A store subscription
  cannot be ended from here, so the deletion surface says so.

- **A `Discount` is executed, never interpreted.** `CheckoutURL` takes a percentage and a
  label and mints a `duration=once` coupon from it; `CreditAccount` places a positive amount
  of credit on the account's customer, creating one if it has never bought. What decides that
  an account is owed either lives in `internal/identity/promo`, which this package does not
  import — a discount is a reason to buy, and the scope above is the subscription itself. The
  sign convention is applied in exactly one place (`creditCustomerBalance`): the provider's
  positive balance is a DEBT, so a caller passing a signed amount would eventually bill
  somebody for a reward.

- **`hasCollectedPayment` is not `invoices`, and must not become it.** The receipt list
  returns an empty slice when the provider fails and falls back to `amount_due` when
  `amount_paid` is zero, so a declined charge does not render as a free month. Both are right
  for a receipt list and both are wrong for deciding whether money moved: the first reads a
  network blip as "collected nothing" and silently denies a reward somebody earned, the
  second reads an unpaid invoice as a payment.

- **`current_period_end` lives on the subscription ITEM, not on the subscription**, and
  reading the wrong one is not a cosmetic miss. The provider moved it — a subscription can
  hold items on different cycles, so the field stopped having one answer at the top — and a
  client that reads only the old place gets zero for every subscriber. The first draft turned
  a zero into a never-expires sentinel, which would have made every subscriber permanent and
  stopped cancellation taking effect, silently and in the direction of giving the product
  away. Both places are read now, the furthest wins, and **a period end that cannot be read
  entitles nobody**: a Stripe subscription always has one, so an unreadable end means the
  wrong field, not "forever".

- **An empty price list confers Pro on NOBODY.** A deployment that forgot to name its price
  must refuse to make anyone Pro rather than make everyone Pro — which is why `Enabled()`
  requires the list and there is no default.

- **The signature covers the RAW body — `c.Request().Body()`, NOT Fiber's `Ctx.Body()`.**
  Never a re-marshalled struct either: the same event serialised differently is different
  bytes, and a valid delivery would be rejected. Fiber's `Ctx.Body()` looks like the right
  call and is not — it honours `Content-Encoding` and decompresses, chaining up to three
  layers. On the one unauthenticated POST in the app that is a hole with two sides: what the
  HMAC covers becomes a header the sender writes, and the decoding happens BEFORE the
  signature is checked while the server's 8MB `BodyLimit` bounds only the compressed body, so
  a few megabytes of brotli from anyone at all are an unbounded allocation. The scheme is
  HMAC-SHA256 over `"<t>.<raw body>"` with the endpoint secret, and **every scheme but `v1`
  is ignored** — the provider's own instruction, and a downgrade defence: they send a
  deliberately fake `v0` on test deliveries, so a verifier that accepted any scheme would
  accept a signature it never checked.

- **EVERY `v1` element is tried, not just one.** While two endpoint secrets are active the
  provider signs each delivery with both and sends two `v1`s in one header, in no promised
  order — so a verifier keeping a single one rejects roughly half of all deliveries for the
  length of the rollover. Which is exactly when a secret is being rotated because it leaked.

- **A refusal to VERIFY is 401; a refusal to PARSE is 400.** Both are permanent, and the
  status is the only way to say so. Answering a body that can never parse with something the
  provider treats as retryable is how an endpoint gets retried for three days and then
  disabled, taking the renewals with it. `ErrBadSignature` is what the handler branches on.

- **The customer binding is WRITE-ONCE** (`SetStripeCustomerID` is `AND stripe_customer_id
  IS NULL`), and that is a security property. `stripeProvider.account` falls back to the account
  reference the provider echoes back whenever no binding exists yet, and on the Payment Link
  path that reference is attacker-supplied — `?client_reference_id=` is a query parameter
  anyone opening the link may set. A binding that could be REPLACED would let somebody paying
  for their own subscription repoint another person's account at their customer: the victim's
  own subscription is orphaned (nothing reads a customer no user points at, so the reconciler
  never touches it again) and their plan then follows the attacker's card. Refusing costs
  nothing the system needs — the self-healing rebind in `Apply` is precisely the NULL case,
  and an account that genuinely has to move is a support ticket and one `UPDATE`.

- **The public price cache never holds its lock across a provider call, and a FAILURE expires
  it too.** `/api/v1/plans` is public, unauthenticated and unrate-limited, and most of the
  traffic reaching it is crawlers. A lock spanning the network serialises every visitor
  behind one third-party request; a failure that does not set a backoff turns each of those
  page views into another call to a provider that is already struggling, spending the API
  rate limit the webhook's own reads need. One refresh is in flight at a time and everyone
  else is served the held answer.

- **The signed timestamp is checked against a window, and the window is PER PROVIDER.**
  Without one a captured delivery is a bearer credential that replays forever.

  Five minutes for Stripe — their own default tolerance — because the window bounds the age of
  the SIGNATURE rather than of the event, and Stripe re-signs every retry. Ninety minutes for
  RevenueCat, because their documentation does not say whether they re-sign and their last
  retry lands 80 minutes after the first: a five-minute window there would reject every retry
  and leave the reconciler as the only path, silently. Widening costs little, since a replay is
  already idempotent by event id; narrowing wrongly costs paid subscriptions. Narrow it once a
  real retried delivery has been inspected — task 7.2 of `add-store-purchases`.

- **The account id travels in TWO places, and both earn their keep.**
  `client_reference_id` comes back on the completed checkout — the ONE event that arrives
  before any customer binding exists. The customer's metadata survives that event, which is
  how every later renewal is attributed. Neither alone covers the whole life of a
  subscription.

- **`users.stripe_customer_id` exists because the reconciler runs the OTHER way round.** A
  webhook names a customer and we look up the user; a scheduled re-check starts from a user
  and has to name the customer. Without the stored binding that direction has no answer.

- **Checkout reuses a known customer.** A second purchase that created a second customer for
  one person would leave two subscriptions nobody sums.

- **Checkout binds a customer BEFORE opening a session.** Failed first purchases must be
  reachable by their owner, including accounts still on Free. The existing write-once
  setter and re-read select the winner of a concurrent bind. Payment history reads the
  latest 20 customer-scoped **charges**, not PaymentIntents: retrying one intent creates
  another charge. Only masked card fields and allowlisted display reasons leave the
  service; risk scores and raw provider messages never do. A provider failure is an error,
  not an empty history. Older attempts under customers that were never bound are not
  recovered through matching email or caller-supplied account references.

- **A tier change on a known customer reuses their existing subscription, never a second
  Checkout Session.** `CheckoutURL` reads the customer's current subscriptions
  (`decideCheckoutTarget`, in `entitlement.go`) and, if one already entitles them, calls
  `client.updateSubscriptionPrice` to swap that subscription's item to the new price with
  proration — it never opens a new Checkout Session for an existing subscriber. This is the
  fix for a real production incident: before it existed, "Upgrade to Ultra" on an active Pro
  subscriber opened a second, independent subscription, and both kept billing in parallel.
  A failure reading the customer's current subscriptions fails the whole call rather than
  falling back to a new checkout — falling back would silently recreate the bug. A
  subscription carrying more than one item (the shape `billedSubscription`'s own comment
  describes an upgrade through the provider's portal leaving behind) refuses rather than
  guessing which item's price to replace — item order is not a documented guarantee, the same
  reason `tierFirst` exists instead of trusting raw order. `updateSubscriptionPrice` carries a
  fresh idempotency key per call, because it creates a proration invoice item and a low-level
  HTTP retry replaying the same request must not bill it twice. `CheckoutURL`'s returned
  `Discount` is what was actually APPLIED, never the one offered: an in-place update never
  applies one, so its caller (the `/billing/checkout` handler) must not report a discount that
  never touched the customer's bill.

- **Absent credentials mean disabled, never an error.** `ConfigFromEnv` cannot fail and `New`
  cannot fail. `Enabled()` gates the subsystem; `CanCheckout()` additionally needs a site URL
  to return a buyer to, and is separate on purpose — subscriptions already sold keep
  renewing, and refusing to record their renewals because nobody can start a NEW purchase
  would lose money we have been paid.

## Sponsored top-ups (one-off payments)

A top-up is a checkout session with `metadata.kind=sponsored_topup`. The same invariants hold:

- **Signal, not fact.** `Service.Apply` takes only the session id from the delivery and RE-READS
  `GET /v1/checkout/sessions/{id}`. It credits only `mode=payment`, `payment_status=paid`,
  `currency=usd`, and the amount is the re-read `amount_total`, never a number in the event.
  Campaign and payer come from the re-read metadata and the crediter checks the campaign
  belongs to that payer. `async_payment_succeeded` credits an unpaid-at-completion session later.
- **Record, answer 200, then apply; processed only after the credit.** The event is stamped
  processed only after the credit committed. A failed credit (or no crediter wired) leaves it
  unprocessed and `cmd/billing-sync` replays it; the stored payload is read back for that, since
  the session id lives in it. A permanently invalid payment (`ErrPaymentInvalid`) is stamped, not
  retried forever. Other events of the same payment (payment_intent, charge) are stamped without
  a subscription sync, which would find no customer and mislabel them unattributable.
- **Layering.** `engage/sponsored` imports billing, never the reverse: billing defines
  `TopupCrediter` and `Service.SetTopupCrediter`, the wiring (`handler.go`, `cmd/billing-sync`)
  injects sponsored. Credit is idempotent by `stripe_session_id` UNIQUE.
- **Refunds.** `RefundPaymentIntent` carries a per-top-up idempotency key and `refunded_at` is
  stamped by sponsored only after the provider confirmed. A payment for a campaign already
  rejected or ended is recorded with `credited=false`, not added to the budget, and refunded.
- Top-ups never touch `users` entitlement columns. The minimum amount is
  `SPONSORED_MIN_TOPUP_CENTS` (default 2900), enforced when the checkout is created.

## Paid job removals (one-off payments)

A removal is a checkout session with `metadata.kind=job_removal` and `metadata.job_id`, opened
by the public `POST /api/v1/job-removals` (the /job-removal page) without an account, at a
fixed $100 (`removalCents`, also stated on the page). It shares the top-up path in `payment.go`: the
session is re-read, only a paid USD `mode=payment` session is applied, and the event is stamped
only after the removal committed. `engage/jobremoval` applies it through the `JobRemover` seam:
one statement records `job_removals` (UNIQUE `stripe_session_id`) and closes the job as
`employer_deleted`, which `jobs_read` hides and the ingest write paths never reopen, then purges
`/jobs/<slug>` from the Cloudflare cache by prefix (`CLOUDFLARE_ZONE_ID`,
`CLOUDFLARE_PURGE_TOKEN`; without them the cached page expires within a day). No refund path.

## The provider contract, as read

From Stripe's documentation on **2026-09-03**. Re-read it if the client starts failing in a
way the tests do not reproduce.

- Envelope: `{"id": "evt_…", "type": "…", "data": {"object": {…}}}`. Redeliveries reuse the
  id, which is what makes it the idempotency key.
- Signature: `Stripe-Signature: t=<unix>,v1=<hex>[,v0=…]`, HMAC-SHA256 over
  `"<t>.<raw body>"` with the `whsec_` endpoint secret.
- Subscriptions: `GET /v1/subscriptions?customer=…&status=all&expand[]=data.items.data.price&expand[]=data.latest_invoice`
  with `Authorization: Bearer sk_…`. **The price must be expanded** or the items carry a bare
  id string with nothing to match on, and **`current_period_end` is on the item** — verified
  against a real subscription rather than a stub, which is the only way that one shows up.
- Checkout: `POST /v1/checkout/sessions`, form-encoded. Management: `POST
  /v1/billing_portal/sessions`, which returns a short-lived URL. Changing an existing
  subscription's price: `POST /v1/subscriptions/{id}` with `items[0][id]`, `items[0][price]`
  and `proration_behavior`.
- Delivery: unordered, duplicates possible, retried for up to three days; an endpoint the
  provider decides is broken can be disabled sooner than that.

## Placement

The `identity` block, layer 3: a subscription is an attribute of the account. The constraint
that pushed `internal/ai/plan` out of this block — `ai` and `identity` share a layer, so
`ai/assistant` could not import it — does not reach here. `plan` never imports this package,
and billing's callers are the webhook handler in `api` and a binary in `cmd/`, both of which
may import anything.

## What is deliberately absent

**Checkout, a management portal, prices and receipts behind the provider seam.** They are
Stripe's alone and live on `Service`, not on the `provider` interface. A store subscription is
bought, changed, cancelled and refunded inside the App Store or Google Play, where we have no
API and no business having one — so putting them behind the seam would give RevenueCat four
methods that can only answer "not applicable", and an interface whose implementations refuse
half of it is a union type wearing an abstraction's clothes.

**A local subscription state machine.** No status, no period, no price stored. The provider
owns those and they are one API call away; a copy here could only disagree.

**A cancellation flow of our own.** The provider's portal owns it, and we link to it. A flow
we wrote would be one more thing that can disagree with what actually happened to the money.
What we end ourselves is only what the customer has already ended: a cancelled plan whose
renewal is unpaid, and the plan of a deleted account.
