<script lang="ts">
  import { untrack } from 'svelte';
  import { buttonVariants, cn, type ButtonVariant } from '#lib/ui/index.js';
  import { resolve } from '$app/paths';
  import { openCheckout } from '#lib/checkout.js';
  import { api } from '#lib/api.js';
  import { isAuthenticated } from '#lib/auth.svelte.js';
  import { savingPercent } from '#lib/planPrice.js';
  import { promptLogin } from '#lib/signin.js';
  import type { ApiPlan, PublicPrice } from '#lib/types.js';
  import BillingIntervalTabs from './BillingIntervalTabs.svelte';
  import PlanPrice from './PlanPrice.svelte';

  // `buttonVariant`: the API's own page sells the API, so its buttons are the page's CTA;
  // under the Pro plan on /pricing they step down to outline so Pro keeps the one fill.
  // `initialInterval`: the tab it opens on. Yearly unless the caller says otherwise — the
  // /jobs-api ad variants open on Monthly, the price their ads quote.
  const {
    prices,
    buttonVariant = 'cta',
    initialInterval = 'year',
  }: { prices: PublicPrice[]; buttonVariant?: ButtonVariant; initialInterval?: 'month' | 'year' } = $props();

  const TIERS = ['api', 'api_data'] as const;
  type Tier = (typeof TIERS)[number];
  const own = (tier: Tier) => prices.filter((p) => p.tier === tier);
  const monthlyOf = (tier: Tier) => own(tier).find((p) => p.interval === 'month') ?? null;
  const yearlyOf = (tier: Tier) => own(tier).find((p) => p.interval === 'year') ?? null;

  // Yearly is the default: it is the cheaper way to hold a plan, and the tab says by how much.
  let interval = $state<'month' | 'year'>(untrack(() => initialInterval));

  // The Yearly badge is the smaller of the tiers' savings, so it never promises one a tier lacks.
  const yearSaving = $derived.by(() => {
    const both = TIERS.filter((t) => yearlyOf(t) && monthlyOf(t));
    return both.length > 0 ? Math.min(...both.map((t) => savingPercent(yearlyOf(t), monthlyOf(t)))) : 0;
  });
  // A tab for each interval some tier sells, so a deployment selling one shows no switch.
  const tabs = $derived(
    (
      [
        { id: 'month', label: 'Monthly', saving: 0 },
        { id: 'year', label: 'Yearly', saving: yearSaving },
      ] as const
    ).filter((t) => TIERS.some((tier) => own(tier).some((p) => p.interval === t.id))),
  );
  const active = $derived(tabs.find((t) => t.id === interval)?.id ?? tabs[0]?.id);

  // One card per tier, and only for a tier that is actually sold: its price for the picked
  // interval, else its monthly one, else whatever it offers — a tier sold only monthly keeps
  // its card on Yearly rather than vanishing.
  const pick = (tier: Tier) => {
    const list = own(tier);
    return list.find((p) => p.interval === active) ?? monthlyOf(tier) ?? list[0] ?? null;
  };
  const apiPrice = $derived(pick('api'));
  const dataPrice = $derived(pick('api_data'));

  // The tier the caller already holds, so its card says so instead of selling it again.
  let held = $state<ApiPlan['tier']>('');
  // Cleared first: a sign-out or account switch without a reload must not keep the last tier.
  $effect(() => {
    held = '';
    if (!isAuthenticated()) return;
    let live = true;
    api
      .getApiPlan()
      .then((p) => live && (held = p.tier))
      .catch(() => {});
    return () => {
      live = false;
    };
  });

  // Which plan's checkout is opening, so only its own button says so.
  let busyId = $state<string | null>(null);
  let error = $state<string | null>(null);

  async function buy(p: PublicPrice) {
    if (busyId) return;
    busyId = p.id;
    error = null;
    try {
      await openCheckout(p.id);
    } catch {
      error = 'Checkout is not available right now. Please try again in a moment.';
      busyId = null;
    }
  }

  const cards = $derived.by(() => {
    return [
      apiPrice && {
        price: apiPrice,
        monthly: monthlyOf('api'),
        name: 'API',
        blurb: 'For a job board, a bot or an agent that reads the catalogue.',
        perks: [
          '1,200 requests per minute, up to 100 results per page',
          'Every search filter and company data',
          'The original employer link of every job',
          'Store and show the postings in your product, under the data licence',
        ],
      },
      dataPrice && {
        price: dataPrice,
        monthly: monthlyOf('api_data'),
        name: 'Data',
        blurb: 'For mirroring the catalogue at volume.',
        perks: [
          'Everything in API',
          '6,000 requests per minute on the original-link endpoints',
          'Daily bulk catalogue files',
        ],
      },
    ].filter((c) => !!c);
  });
</script>

{#if cards.length > 0}
  <section id="api" class="flex scroll-mt-20 flex-col gap-6">
    <header class="flex flex-col items-center gap-2 text-center">
      <h2 class="text-2xl font-semibold tracking-tight">Jobs API</h2>
      <p class="max-w-2xl text-balance text-muted-foreground">
        The read API is free for personal and non-commercial use. An API plan licenses the data for use in your product.
        Send a full-access key as
        <code class="text-sm">Authorization: Bearer</code>.
      </p>
      <p class="max-w-2xl text-balance text-sm text-muted-foreground">
        Without a plan: no key needed, 300 requests per minute per IP (300 per account with a free account's key), no
        commercial use. Every tier returns up to 100 results per page. A plan needs a free freehire account.
      </p>
      <p class="max-w-2xl text-balance text-sm text-muted-foreground">
        API plans are billed separately from Pro. You do not need Pro to use the API, and an API plan does not include
        Pro's AI job-search features.
      </p>
    </header>

    {#if tabs.length > 1}
      <BillingIntervalTabs {tabs} {active} onSelect={(id) => (interval = id)} panelId="api-plans" />
    {/if}

    <div
      id="api-plans"
      role={tabs.length > 1 ? 'tabpanel' : undefined}
      aria-labelledby={tabs.length > 1 ? `api-plans-tab-${active}` : undefined}
      class="grid gap-4 sm:grid-cols-2"
    >
      {#each cards as card (card.name)}
        <section class="flex flex-col gap-4 rounded-xl border border-border p-6">
          <div class="flex flex-col gap-1">
            <h3 class="text-lg font-semibold">{card.name}</h3>
            <PlanPrice price={card.price} monthly={card.monthly} />
            <p class="text-sm text-muted-foreground">{card.blurb}</p>
          </div>
          <ul class="flex flex-col gap-2 text-sm">
            {#each card.perks as perk (perk)}
              <li class="border-b border-border/60 pb-2 text-muted-foreground">{perk}</li>
            {/each}
          </ul>
          {#if held === card.price.tier}
            <a href={resolve('/my/api')} class={cn(buttonVariants({ variant: 'outline', size: 'lg' }), 'mt-auto')}>
              Your current plan · Open API workspace
            </a>
          {:else if isAuthenticated()}
            <button
              type="button"
              class={cn(buttonVariants({ variant: buttonVariant, size: 'lg' }), 'mt-auto disabled:opacity-60')}
              disabled={busyId !== null}
              onclick={() => buy(card.price)}
            >
              {busyId === card.price.id ? 'Opening checkout…' : `Get ${card.name}`}
            </button>
          {:else}
            <button
              type="button"
              class={cn(buttonVariants({ variant: buttonVariant, size: 'lg' }), 'mt-auto')}
              onclick={promptLogin}
            >
              Sign in to subscribe
            </button>
          {/if}
        </section>
      {/each}
    </div>
    {#if error}
      <p class="text-center text-sm text-destructive" role="alert">{error}</p>
    {/if}
    <p class="text-center text-sm text-muted-foreground">
      What the API carries and who it is for is on the
      <a href={resolve('/jobs-api')} class="font-medium text-foreground underline-offset-4 hover:underline">Jobs API</a>
      page. Keys live on your
      <a
        href={resolve('/my/integrations/api-keys')}
        class="font-medium text-foreground underline-offset-4 hover:underline"
      >
        API keys
      </a>
      page. What you may do with the data is in the
      <!-- eslint-disable svelte/no-navigation-without-resolve -- resolve() is applied; the rule cannot see through the appended section anchor -->
      <a
        href={resolve('/terms') + '#data-licence'}
        class="font-medium text-foreground underline-offset-4 hover:underline"
      >
        data licence
      </a><!-- eslint-enable svelte/no-navigation-without-resolve -->.
    </p>
  </section>
{/if}
