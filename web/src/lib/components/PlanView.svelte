<script lang="ts">
  import { buttonVariants } from '#lib/ui/index.js';
  import { resolve } from '$app/paths';
  import { replaceState } from '$app/navigation';
  import { page } from '$app/state';
  import { track } from '#lib/analytics.js';
  import { sessionStore } from '#lib/browserStorage.js';
  import { claimCheckoutPurchase } from '#lib/purchaseTracking.js';
  import { api } from '#lib/api.js';
  import { currentUser, isAuthenticated } from '#lib/auth.svelte.js';
  import { locale } from '#lib/i18n/currentLocale.svelte.js';
  import { format, plural, t, tokenLabel } from '#lib/i18n/t.js';
  import { formatMinorUnits } from '#lib/money.js';
  import type { AiUsage, ApiPlan, BillingOverview, PlanState, UsageHistoryEntry } from '#lib/types.js';
  import { messages } from './PlanView.messages';
  import States from './States.svelte';
  import PaymentHistory from './PaymentHistory.svelte';
  import TailorCheckoutResume from './TailorCheckoutResume.svelte';

  const s = $derived(t(messages, locale()));

  // The plan page: which plan the caller is on, what each metered feature allows today and
  // how much of it they have used, plus the history of what they spent it on. Read-only —
  // never triggers the LLM.
  //
  // It replaces the credits page, and the difference is the noun rather than the numbers: a
  // balance said "you own 12 of something", this says "1 of today's 3 analyses". Nothing
  // here accumulates and nothing is a currency.
  let plan = $state<PlanState | null>(null);
  const userId = $derived(currentUser()?.id);
  let planReadVersion = 0;

  // The plan's own name, from the strings rather than from a ternary that can only know two
  // of them. A tier the strings have no label for falls back to what the API called it,
  // which is wrong-looking rather than silently reading as "Free".
  const planLabel = (tier: PlanState['plan']) =>
    tier === 'ultra' ? s.planStrip.ultra : tier === 'pro' ? s.planStrip.pro : s.planStrip.free;

  // A metered feature's name. `feature` is a stable API key, and one the strings have no
  // label for yet (a feature shipped before its translation) is humanised rather than
  // printed raw: "cover-letter" on the page reads as a bug, "Cover letter" merely as plain.
  const featureLabel = (feature: string) => {
    const label = tokenLabel(s.today.features, feature);
    if (label !== feature) return label;
    const words = feature.split(/[-_]+/).filter(Boolean).join(' ');
    return words.charAt(0).toUpperCase() + words.slice(1);
  };
  const unlimitedFeatures = $derived(
    (plan?.allowances ?? []).filter((a) => a.unlimited).map((a) => featureLabel(a.feature)),
  );
  let history = $state<UsageHistoryEntry[]>([]);
  let status = $state<'loading' | 'error' | 'ready'>('loading');

  // Gateway activity is beta-only for now. It answers a different question from the
  // allowances — what the account DID, not what it may still do — and the two want
  // watching together for a while before everyone is shown a second number.
  const showUsage = $derived(currentUser()?.beta_tester ?? false);
  let usage = $state<AiUsage | null>(null);

  $effect(() => {
    if (!isAuthenticated() || !showUsage) return;
    // Its own request, and its own failure: the endpoint answers zeroes rather than
    // erroring, so a rejection here means the network went away — which must not take
    // the plan and the history down with it.
    api
      .myUsage()
      .then((u) => (usage = u))
      .catch(() => (usage = null));
  });

  // A return marker is intent to verify, never proof that money moved.
  $effect(() => {
    if (!userId || page.url.searchParams.get('checkout') !== 'success') return;
    let live = true;
    let timer: ReturnType<typeof setTimeout> | undefined;
    async function confirm(accountId: number, remaining: number) {
      try {
        const attempts = await api.billingAttempts();
        if (!live) return;
        const store = sessionStore();
        const purchase = store && claimCheckoutPurchase(accountId, attempts, store);
        if (purchase) {
          track('subscribe', purchase);
          const url = new URL(page.url.href);
          url.searchParams.delete('checkout');
          // eslint-disable-next-line svelte/no-navigation-without-resolve -- shallow cleanup preserves other query parameters
          replaceState(url.pathname + url.search + url.hash, page.state);
          return;
        }
      } catch {
        // The provider may not have exposed the completed charge yet.
      }
      if (live && remaining > 0) timer = setTimeout(() => void confirm(accountId, remaining - 1), 2000);
    }
    void confirm(userId, 4);
    return () => {
      live = false;
      clearTimeout(timer);
    };
  });

  // Where a subscriber changes their card or cancels — the provider's own page. Null when
  // there is no subscription to manage, which is the ordinary state for a free account.
  let manageUrl = $state<string | null>(null);

  // The API product is billed apart from Pro, and a checkout for it lands on this page too.
  // Without its own strip an API subscriber read "Free" and an upgrade button here and paid
  // for Pro as well, thinking the API needed it.
  let apiPlan = $state<ApiPlan | null>(null);
  // A failed read is said, not shown as "no API plan": that is the state that misled them.
  let apiPlanFailed = $state(false);
  // Cleared first, like the billing effect below, so one account's plan never shows to the next.
  $effect(() => {
    apiPlan = null;
    apiPlanFailed = false;
    if (!isAuthenticated()) return;
    let live = true;
    api
      .getApiPlan()
      .then((p) => live && (apiPlan = p))
      .catch(() => live && (apiPlanFailed = true));
    return () => {
      live = false;
    };
  });
  const hasApiPlan = $derived(!!apiPlan?.tier);

  // What is being paid and what has been taken. Null for a free account, and for a provider
  // we could not reach — in both cases the section is simply absent, because a billing
  // section that cannot show the money is worse than none.
  let billing = $state<BillingOverview | null>(null);

  // Both are asked for together, and only for a plan that could have a subscription behind
  // it: a free account has none by definition, and asking anyway spends two provider
  // round-trips per page view to be told 404 — the answer `plan` already gave us.
  //
  // They are cleared FIRST, on every run. What is on screen belongs to the plan we last
  // read, so when that changes — a subscription lapses, or another account signs in without
  // a reload — leaving it there shows one person's invoices and receipt links to the next.
  // `live` drops a slow response from a plan we have since moved off, which is the same
  // leak arriving late.
  // Any PAID plan, not pro specifically. Asking `=== 'pro'` left an Ultra subscriber with no
  // receipts and no link to the provider's portal — and that portal is the only place a
  // subscription can be changed or cancelled, which is why we write no flow of our own.
  $effect(() => {
    const paid = plan?.plan === 'pro' || plan?.plan === 'ultra';
    billing = null;
    manageUrl = null;
    if (!paid && !hasApiPlan) return;

    let live = true;
    // The overview describes the Pro/Ultra subscription only; an API-only customer has the
    // provider's portal for receipts.
    if (paid)
      api
        .billingSubscription()
        .then((b) => live && (billing = b))
        .catch(() => {});
    api
      .billingManageUrl()
      .then(({ url }) => live && (manageUrl = url))
      .catch(() => {});
    return () => {
      live = false;
    };
  });

  // Whether Ultra is currently offered at all, read off the same public prices list
  // /pricing itself renders its Ultra column from — one source of truth about what is for
  // sale, rather than a second signal that could drift from it. Scoped to a Pro account:
  // it is the only plan.plan value the "Upgrade to Ultra" CTA below is offered for.
  let ultraOffered = $state(false);
  $effect(() => {
    // Cleared first, on every run — the same reason the billing effect above does: what is
    // on screen belongs to the plan we last read, so a stale true surviving a plan change
    // must not linger.
    ultraOffered = false;
    if (plan?.plan !== 'pro') return;
    let live = true;
    api
      .plans()
      .then((m) => live && (ultraOffered = m.prices.some((p) => p.tier === 'ultra')))
      .catch(() => {});
    return () => {
      live = false;
    };
  });

  const money = formatMinorUnits;

  function load() {
    const owner = userId;
    const version = ++planReadVersion;
    plan = null;
    history = [];
    status = 'loading';
    Promise.all([api.myPlan(), api.myPlanHistory()])
      .then(([p, h]) => {
        if (userId !== owner) return;
        if (version === planReadVersion) plan = p;
        history = h;
        status = 'ready';
      })
      .catch(() => {
        if (userId === owner) status = 'error';
      });
  }

  $effect(() => {
    if (userId === undefined) {
      plan = null;
      history = [];
      return;
    }
    load();
  });

  function acceptFreshPlan(fresh: PlanState) {
    // The checkout poll may finish before an older plan read waiting on usage history.
    ++planReadVersion;
    plan = fresh;
  }

  const fmtDate = (iso: string) =>
    new Date(iso).toLocaleDateString(undefined, { month: 'short', day: 'numeric', year: 'numeric' });
  // When today's allowance starts over, in the reader's own clock rather than in UTC — the
  // day is keyed in UTC, but "resets at 3am" is what actually happens to them.
  const fmtTime = (iso: string) => new Date(iso).toLocaleTimeString(undefined, { hour: 'numeric', minute: '2-digit' });
</script>

{#if !isAuthenticated()}
  <p class="py-12 text-center text-sm text-muted-foreground">{s.signedOut}</p>
{:else}
  <div class="flex flex-col gap-6">
    <div class="flex flex-col gap-1">
      <h2 class="text-lg font-semibold tracking-tight">{s.title}</h2>
      <p class="text-sm text-muted-foreground">{s.description}</p>
    </div>

    <!-- A tailoring task left for the purchase. Its own fresh reads decide whether it may
         continue; the return marker only tells it to look harder. -->
    <TailorCheckoutResume
      {plan}
      returned={page.url.searchParams.get('checkout') === 'success'}
      onPlan={acceptFreshPlan}
    />

    {#if plan}
      <!-- The plan strip. On Pro it states when the subscription runs to; on Free it offers
           the upgrade — but only once we know there is somewhere to send them. -->
      <div
        class="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-brand/30 bg-brand/[0.03] px-4 py-3"
      >
        <div class="flex flex-col gap-0.5">
          <span class="text-base font-semibold">
            {planLabel(plan.plan)}
          </span>
          {#if plan.plan !== 'free' && plan.pro_until}
            <span class="text-xs text-muted-foreground">
              {s.planStrip.runsUntilPrefix}
              {fmtDate(plan.pro_until)}
            </span>
          {:else if plan.plan === 'free'}
            <span class="text-xs text-muted-foreground">
              {hasApiPlan ? s.planStrip.freeWithApi : s.planStrip.freeSubtitle}
            </span>
          {/if}
        </div>
        <!-- Both, not one or the other. A subscriber below the top tier has two things to do
             here and they are different: buy the plan above, and change or cancel the one
             they have. Showing only "Manage subscription" left a Pro subscriber with no way
             to reach Ultra from the page that tells them what plan they are on — but only
             while Ultra is actually for sale; advertising a tier nobody can buy is worse
             than not offering an upgrade at all. -->
        <div class="flex shrink-0 flex-wrap items-center gap-2">
          {#if plan.plan === 'free' || (plan.plan === 'pro' && ultraOffered)}
            <!-- To /pricing rather than straight to checkout: the choice between monthly and
                 annual belongs on a page that can explain it, and sending someone to a payment
                 form without it silently sells them the monthly one. -->
            <a class={buttonVariants({ variant: 'cta', size: 'sm' })} href={resolve('/pricing')}>
              {plan.plan === 'free' ? s.planStrip.upgrade : s.planStrip.upgradeUltra}
            </a>
          {/if}
          <!-- eslint-disable svelte/no-navigation-without-resolve -- the payment provider's own page, not a SvelteKit route -->
          {#if manageUrl}
            <a
              class="rounded-md border border-border px-3 py-1.5 text-sm font-medium"
              href={manageUrl}
              target="_blank"
              rel="noopener noreferrer"
            >
              {s.planStrip.manageSubscription}
            </a>
          {/if}
          <!-- eslint-enable svelte/no-navigation-without-resolve -->
        </div>
      </div>

      {#if apiPlanFailed}
        <p class="text-xs text-muted-foreground">{s.apiStrip.loadError}</p>
      {:else if apiPlan?.tier}
        <div class="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-border px-4 py-3">
          <div class="flex flex-col gap-0.5">
            <span class="text-base font-semibold">{s.apiStrip.tiers[apiPlan.tier]}</span>
            <span class="text-xs text-muted-foreground">
              {#if apiPlan.until}
                {s.planStrip.runsUntilPrefix} {fmtDate(apiPlan.until)} ·
              {/if}{s.apiStrip.separate}
            </span>
          </div>
          <a class="rounded-md border border-border px-3 py-1.5 text-sm font-medium" href={resolve('/my/api')}>
            {s.apiStrip.keys}
          </a>
        </div>
      {/if}

      {#if billing}
        <div class="flex flex-col gap-3">
          <h2 class="text-sm font-semibold">{s.subscription.heading}</h2>
          <div class="flex flex-col gap-3 rounded-lg border border-border px-4 py-3">
            <div class="flex flex-wrap items-baseline justify-between gap-2">
              <span class="text-sm font-medium">
                {money(billing.amount_cents, billing.currency)} /
                {tokenLabel(s.subscription.interval, billing.interval)}
              </span>
              <span class="text-xs text-muted-foreground">
                {tokenLabel(s.subscription.status, billing.status)}
              </span>
            </div>
            {#if billing.multiple_subscriptions}
              <p class="text-xs text-destructive">{s.subscription.duplicateWarning}</p>
            {/if}

            <!-- One date or the other, never both: a renewal date beside a cancellation is
                 the contradiction that generates support mail. -->
            {#if billing.ends_at}
              <p class="text-xs text-muted-foreground">
                {s.subscription.cancelledPrefix}
                {fmtDate(billing.ends_at)}
              </p>
            {:else if billing.renews_at}
              <p class="text-xs text-muted-foreground">
                {s.subscription.nextChargePrefix}
                {fmtDate(billing.renews_at)}
              </p>
            {/if}

            {#if billing.invoices.length > 0}
              <ul class="flex flex-col divide-y divide-border/60 border-t border-border/60">
                {#each billing.invoices as inv (inv.id)}
                  <li class="flex items-center justify-between gap-3 py-2 text-sm">
                    <span class="text-muted-foreground">{fmtDate(inv.date)}</span>
                    <span class="flex items-center gap-3">
                      <span class="tabular-nums">{money(inv.amount_cents, inv.currency)}</span>
                      {#if inv.status !== 'paid'}
                        <span class="text-xs text-destructive">{inv.status}</span>
                      {/if}
                      {#if inv.receipt_url}
                        <!-- eslint-disable svelte/no-navigation-without-resolve -- the payment provider's hosted invoice, not a SvelteKit route -->
                        <a class="text-xs underline" href={inv.receipt_url} target="_blank" rel="noopener noreferrer">
                          {s.subscription.receipt}
                        </a><!-- eslint-enable svelte/no-navigation-without-resolve -->
                      {/if}
                    </span>
                  </li>
                {/each}
              </ul>
            {/if}
          </div>
        </div>
      {/if}
    {/if}

    <PaymentHistory />

    {#if plan}
      <div class="flex flex-col gap-3">
        <div class="flex items-baseline justify-between gap-3">
          <h2 class="text-sm font-semibold">{s.today.heading}</h2>
          <span class="text-xs text-muted-foreground">
            {s.today.resetsAtPrefix}
            {fmtTime(plan.resets_at)}
          </span>
        </div>
        <!-- The metered rows are the ones a reader checks, so they get a row each; every
             unlimited feature shares one closing row instead of repeating "Unlimited". -->
        <ul class="flex flex-col divide-y divide-border rounded-lg border border-border">
          {#each plan.allowances.filter((a) => !a.unlimited) as a (a.feature)}
            <li class="flex items-center justify-between gap-3 px-4 py-3">
              <span class="truncate text-sm font-medium">{featureLabel(a.feature)}</span>
              {#if !a.limit}
                <!-- The API omits a zero limit. Printing it left a dangling "0 /"; a zero
                     allowance is a feature this plan does not include, so it says that. -->
                <span class="shrink-0 text-sm text-muted-foreground">
                  {format(s.today.notOnPlan, { plan: planLabel(plan.plan) })}
                </span>
              {:else}
                <span class="shrink-0 text-sm tabular-nums {a.used >= a.limit ? 'text-muted-foreground' : ''}">
                  {a.used} / {a.limit}
                </span>
              {/if}
            </li>
          {/each}
          {#if unlimitedFeatures.length}
            <li class="flex items-start justify-between gap-3 px-4 py-3">
              <span class="text-sm text-muted-foreground">{unlimitedFeatures.join(' · ')}</span>
              <span class="shrink-0 text-sm text-muted-foreground">{s.today.unlimited}</span>
            </li>
          {/if}
        </ul>
      </div>
    {/if}

    {#if showUsage && usage}
      <div class="flex flex-col gap-2">
        <h2 class="text-sm font-semibold">{s.usage.heading}</h2>
        <div class="rounded-lg border border-border px-5 py-4">
          <div class="flex items-baseline gap-2">
            <span class="text-2xl font-semibold tabular-nums">{usage.requests}</span>
            <span class="text-sm text-muted-foreground">
              {plural(locale(), usage.requests, s.usage.modelCalls)}
            </span>
          </div>
          <p class="mt-1 text-xs text-muted-foreground">
            {usage.tokens.toLocaleString()}
            {plural(locale(), usage.tokens, s.usage.tokens)}{usage.failed > 0
              ? ` · ${usage.failed} ${s.usage.failedSuffix}`
              : ''}
            · {s.usage.resetsPrefix}
            {fmtDate(usage.resets_at)}
          </p>
          <p class="mt-2 text-xs text-muted-foreground">{s.usage.explanation}</p>
        </div>
      </div>
    {/if}

    <div class="flex flex-col gap-3">
      <h2 class="text-sm font-semibold">{s.history.heading}</h2>
      {#if status === 'loading'}
        <States state="loading" />
      {:else if status === 'error'}
        <States state="error" message={s.history.loadError} onRetry={load} />
      {:else if history.length === 0}
        <States state="empty" message={s.history.empty} />
      {:else}
        <ul class="flex flex-col divide-y divide-border rounded-lg border border-border">
          {#each history as entry, i (i)}
            <!-- One line per entry, the date right-aligned: a log, not a list of cards. -->
            <li class="flex items-center justify-between gap-3 px-4 py-2 text-sm">
              <span class="min-w-0 truncate">
                <span>{entry.label}</span>
                {#if entry.subtitle}<span class="text-muted-foreground">· {entry.subtitle}</span>{/if}
              </span>
              <span class="shrink-0 text-xs tabular-nums text-muted-foreground">{fmtDate(entry.created_at)}</span>
            </li>
          {/each}
        </ul>
      {/if}
    </div>
  </div>
{/if}
