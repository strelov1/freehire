<script lang="ts">
  import JobsApiPricingComparison from './JobsApiPricingComparison.svelte';
  import { resolve } from '$app/paths';
  import {
    ArrowRight,
    Ban,
    Banknote,
    Bot,
    Braces,
    Briefcase,
    Building2,
    ChartColumn,
    ChartLine,
    Check,
    ChevronDown,
    CircleGauge,
    ClockAlert,
    ExternalLink,
    FileArchive,
    Ghost,
    GitBranch,
    HardDrive,
    History,
    LayoutList,
    ListChecks,
    ListTree,
    MapPin,
    SquareTerminal,
    Users,
    Webhook,
  } from '@lucide/svelte';
  import { sourceLabel } from '#lib/sourceLabels.js';
  import { GITHUB_URL } from '#lib/github.svelte.js';
  import { JOBS_API_FAQ } from '#lib/jobsApiFaq.js';
  import type { JobsApiVariant } from '#lib/jobsApiVariants.js';
  import { SOURCE_TYPE_LABELS } from '#lib/labels.js';
  import { SOURCE_LOGO_DOMAINS, sourceLogoUrl } from '#lib/logo.js';
  import type { PlansMatrix, ProviderKind } from '#lib/types.js';
  import { formatCount } from '#lib/utils.js';
  import { Button, EntityLogo } from '#lib/ui/index.js';
  import ApiPlans from './ApiPlans.svelte';
  import JobsApiPlayground from './JobsApiPlayground.svelte';

  // The commercial-use landing for the read API, ordered the way a buyer decides: try it,
  // see where the data comes from, see what it carries, compare it with the alternatives,
  // then price and licence. Every figure comes from the page's loader — the catalogue
  // snapshot, the plans endpoint and the source catalogue — so nothing here can quote a
  // number the API does not stand behind. A missing figure falls back to wording, never to
  // a guess.
  //
  // `variant` is the wording for the paid-search ad group the visitor came from: its own
  // headline and lead, a demo request that matches the ad, the platforms it named first in
  // the strip, the free try as the main action and the monthly price the ad quotes.
  type StripSource = { source: string; kind: ProviderKind; jobs: number };
  const {
    stats,
    plans,
    sources = null,
    variant = null,
  }: {
    stats: { jobs: number | null; companies: number | null; atsPlatforms: number | null };
    plans: PlansMatrix | null;
    /** The largest measured sources, the measured sources ad variants pin, and how many the
     *  catalogue lists in all; null when the source read failed, which drops the strip
     *  rather than showing an empty one. */
    sources?: { total: number; top: StripSource[]; pinned: StripSource[] } | null;
    variant?: JobsApiVariant | null;
  } = $props();

  // The strip: the variant's platforms first, in the order it names them, then the
  // largest of the rest — always the same length as the plain page's.
  const strip = $derived.by(() => {
    if (!sources) return [];
    const order = variant?.pinnedSources ?? [];
    const first = order.flatMap((name) => sources.pinned.filter((s) => s.source === name));
    const rest = sources.top.filter((s) => !order.includes(s.source));
    return [...first, ...rest].slice(0, sources.top.length);
  });

  const figures = $derived(
    [
      stats.jobs && { value: formatCount(stats.jobs), label: 'open postings, de-duplicated' },
      stats.companies && { value: formatCount(stats.companies), label: 'companies with profiles' },
      stats.atsPlatforms && { value: String(stats.atsPlatforms), label: 'ATS platforms read directly' },
    ].filter((f) => !!f),
  );

  const promises = ['No key needed to try', 'Flat monthly price', 'Cancel any time', 'Open source'];

  // The search a source tile links to — the same filter /sources links its counts to, so the
  // number on the tile is the number the search opens.
  const jobsHref = (source: string) => `${resolve('/jobs')}?source=${encodeURIComponent(source)}`;

  const audiences = [
    {
      icon: LayoutList,
      title: 'Job boards',
      body: 'Fill a niche board by country, category or stack, and keep it current without running a crawler fleet of your own.',
    },
    {
      icon: Users,
      title: 'Recruiting and HR tools',
      body: 'Show live openings beside candidates, track which companies are hiring for what, and link straight to the employer’s own ATS.',
    },
    {
      icon: Bot,
      title: 'AI agents and assistants',
      body: 'Give a product’s agent a real catalogue to search — structured filters, full descriptions in Markdown, no scraping.',
    },
    {
      icon: ChartColumn,
      title: 'Market research',
      body: 'Count demand by skill, seniority, region or work mode, from postings read at the source rather than reposted.',
    },
  ];

  const fields = [
    { icon: Briefcase, name: 'Role', body: 'title, category, seniority, employment type, skills' },
    { icon: MapPin, name: 'Place', body: 'countries, regions, cities, metros, work mode (remote / hybrid / on-site)' },
    { icon: Banknote, name: 'Pay', body: 'salary range, currency and period when the posting states it' },
    { icon: Building2, name: 'Company', body: 'name, slug, industry, size, headquarters, founding year, YC batch' },
    {
      icon: ListChecks,
      name: 'Enrichment',
      body: 'a one-line summary, the requirements split into required and preferred, years of experience',
    },
    { icon: Ghost, name: 'Reality signal', body: 'stale, reposted and mass-posted flags, so you can hide ghost jobs' },
    { icon: ExternalLink, name: 'Apply', body: 'the employer’s own ATS link and the source platform it came from' },
    { icon: History, name: 'Lifecycle', body: 'posted, first and last seen, and closed — a closed posting says so' },
  ];

  const steps = [
    {
      title: 'Call it now',
      body: 'The read API answers without a key. Run the request above, or point your code at it and build.',
    },
    {
      title: 'Pick a plan, create a key',
      body: 'Subscribe below, create a full-access key on your API keys page and send it as a Bearer header.',
    },
    {
      title: 'Ship',
      body: 'A posting that leaves its source is closed, not deleted, and says so in closed_at — your product stays honest.',
    },
  ];

  const channels = [
    {
      icon: Braces,
      title: 'REST API',
      body: 'JSON over HTTPS with an OpenAPI description, every filter the site’s own search has.',
      href: resolve('/docs/api'),
      cta: 'API reference',
    },
    {
      icon: Bot,
      title: 'MCP server',
      body: 'Let Claude, ChatGPT, Grok Build or your own agent search the catalogue through the Model Context Protocol.',
      href: resolve('/mcp'),
      cta: 'Connect over MCP',
    },
    {
      icon: SquareTerminal,
      title: 'CLI',
      body: 'Query the catalogue from a terminal or a cron job, and pipe JSON wherever it needs to go.',
      href: resolve('/cli'),
      cta: 'Install the CLI',
    },
    {
      icon: Webhook,
      title: 'Change feed & webhooks',
      body: 'Follow GET /jobs/changes, or have a webhook told, when a posting opens, closes or reopens — no re-crawling to stay in sync.',
      href: resolve('/docs/api'),
      cta: 'Read the feed docs',
    },
    {
      icon: FileArchive,
      title: 'Daily bulk file',
      body: 'On the Data plan, the whole open catalogue once a day as gzip JSON Lines — load it straight into a warehouse.',
      href: '#plans',
      cta: 'See the Data plan',
    },
  ];

  const proof = [
    {
      icon: GitBranch,
      title: 'Open source',
      body: 'Every adapter, the de-duplication and the API itself are public on GitHub.',
      href: GITHUB_URL,
      external: true,
    },
    {
      icon: CircleGauge,
      title: 'Public status',
      body: 'Crawl health and freshness, measured and published rather than promised.',
      href: resolve('/status'),
    },
    {
      icon: ListTree,
      title: 'Every source listed',
      body: 'Where each posting comes from, how many each source carries and when we last read it.',
      href: resolve('/sources'),
    },
  ];

  const licence = [
    { icon: HardDrive, lead: 'Store', rest: ' what you read and show it in your own product, commercial or not.' },
    { icon: Ban, lead: 'Don’t resell', rest: ' the raw data as a dataset, download or feed of its own.' },
    { icon: ChartLine, lead: 'Analyse', rest: ' it over time and train your own models on it.' },
    {
      icon: ClockAlert,
      lead: 'When the plan ends',
      rest: ', stop showing the postings. What you derived from them — figures, trends, models — stays yours.',
    },
  ];

  const keylessCurl = 'curl "https://freehire.me/api/v1/jobs/search?q=python&countries=us&limit=10"';
</script>

<div class="jobs-api">
  <!-- Hero: the pitch on the left, a live request on the right. The reader this page is for
       decides by the payload, so trying it is the first thing on offer. -->
  <section class="grid-bg relative -mx-4 px-4 pb-14 pt-12 sm:pt-16">
    <div class="grid items-center gap-12 lg:grid-cols-2">
      <div>
        <h1 class="text-balance text-4xl font-semibold leading-none tracking-tighter sm:text-6xl">
          {variant?.headline ?? 'Millions of open jobs, one API, one flat price.'}
        </h1>
        <p class="mt-7 max-w-xl text-lg leading-relaxed text-muted-foreground">
          {#if variant}
            {variant.lead}
          {:else}
            Postings read straight from employers’ own applicant-tracking systems, de-duplicated, classified and linked
            to the company behind them. Use them in your product under a plain licence — <span class="text-foreground"
              >no per-job metering</span
            >, no sales call.
          {/if}
        </p>
        <div class="mt-9 flex flex-wrap items-center gap-3">
          {#if variant}
            <!-- An ad promised a free try without a key, so trying it is the first action. -->
            <Button href="#playground" variant="primary" size="lg">Try it free</Button>
            <Button href="#plans" variant="outline" size="lg">See plans</Button>
          {:else}
            <Button href="#plans" variant="primary" size="lg">See plans</Button>
            <Button href={resolve('/docs/api')} variant="outline" size="lg">API reference</Button>
          {/if}
        </div>
        <ul class="mt-7 grid max-w-md grid-cols-2 gap-x-6 gap-y-2 text-sm text-muted-foreground">
          {#each promises as p (p)}
            <li class="flex items-center gap-2">
              <Check class="size-4 shrink-0 text-primary" aria-hidden="true" />{p}
            </li>
          {/each}
        </ul>
        <!-- Datacircle's own badge, re-laid out wide and short (static/brands/datacircle-ranked.svg):
             their live SVG is a fixed 240x162 card, too tall beside the hero copy.
             shortcut: the rank is frozen in that file (their glyph paths, "freehire" dropped)
             and typed in the footer;
             rebuild it from the live SVG if the ranking moves. -->
        <!-- eslint-disable svelte/no-navigation-without-resolve -- external ranking page opened in a new tab; not an internal route -->
        <a
          href="https://datacircle.dev/best-full-job-posting-api"
          target="_blank"
          rel="noopener"
          class="mt-8 inline-block rounded-sm focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
        >
          <img
            src="/brands/datacircle-ranked.svg"
            alt="Ranked #1 in Datacircle's ranking of the best full job posting APIs, the ones that return the job description"
            width="397"
            height="64"
            loading="lazy"
            class="h-auto max-w-full"
          />
        </a><!-- eslint-enable svelte/no-navigation-without-resolve -->
      </div>

      <!-- Remount on a variant change (an ad visit, then the bare page from the footer) so the
           demo starts on the new preset instead of keeping the old one's filters. -->
      {#key variant}
        <JobsApiPlayground sources={strip} preset={variant?.playground} />
      {/key}
    </div>

    {#if figures.length > 0}
      <dl
        class="mt-14 grid gap-px overflow-hidden rounded-xl border border-border bg-border sm:auto-cols-fr sm:grid-flow-col"
      >
        {#each figures as f (f.label)}
          <div class="bg-background p-5">
            <dt class="text-xs text-muted-foreground">{f.label}</dt>
            <dd class="mt-1 text-3xl font-semibold tabular-nums tracking-tight">{f.value}</dd>
          </div>
        {/each}
      </dl>
    {/if}
  </section>

  {#if sources && strip.length > 0}
    <section class="border-t border-border py-14 sm:py-16">
      <div class="flex flex-wrap items-end justify-between gap-4">
        <div>
          <h2 class="max-w-2xl text-2xl font-semibold tracking-tight sm:text-3xl">
            {sources.total.toLocaleString('en-US')} sources, one schema.
          </h2>
        </div>
        <a
          href={resolve('/sources')}
          class="group inline-flex items-center gap-1.5 text-sm font-medium underline-offset-4 hover:underline"
        >
          All sources
          <ArrowRight class="size-4 transition-transform group-hover:translate-x-0.5" aria-hidden="true" />
        </a>
      </div>
      <ul class="mt-8 grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-4">
        {#each strip as s (s.source)}
          {@const label = sourceLabel(s.source)}
          <li>
            <!-- eslint-disable svelte/no-navigation-without-resolve -- internal /jobs filter link; resolve()d base plus a query string -->
            <a
              href={jobsHref(s.source)}
              class="flex items-center gap-3 rounded-lg border border-border bg-background p-3 transition-colors hover:border-foreground/30 hover:bg-secondary/40"
            >
              <EntityLogo
                name={label}
                src={sourceLogoUrl(label, SOURCE_LOGO_DOMAINS[s.source]) ?? undefined}
                shape="square"
                size="sm"
                class="shrink-0"
              />
              <span class="min-w-0">
                <span class="block truncate text-sm font-medium">{label}</span>
                <span class="block font-mono text-xs text-muted-foreground">
                  {SOURCE_TYPE_LABELS[s.kind] ?? 'Other'} · {formatCount(s.jobs)}
                </span>
              </span>
            </a><!-- eslint-enable svelte/no-navigation-without-resolve -->
          </li>
        {/each}
      </ul>
    </section>
  {/if}

  <section class="border-t border-border py-14 sm:py-16">
    <h2 class="max-w-2xl text-2xl font-semibold tracking-tight sm:text-3xl">
      Built for products that show jobs to people.
    </h2>
    <div class="mt-10 grid gap-4 sm:grid-cols-2">
      {#each audiences as a (a.title)}
        <div class="rounded-xl border border-border p-6">
          <h3 class="flex items-center gap-2.5 font-semibold">
            <a.icon class="size-5 shrink-0 text-muted-foreground" aria-hidden="true" />
            {a.title}
          </h3>
          <p class="mt-2 text-sm leading-relaxed text-muted-foreground">{a.body}</p>
        </div>
      {/each}
    </div>
  </section>

  <section class="border-t border-border py-14 sm:py-16">
    <h2 class="max-w-2xl text-2xl font-semibold tracking-tight sm:text-3xl">A posting, already structured.</h2>
    <p class="mt-4 max-w-2xl leading-relaxed text-muted-foreground">
      Every field on every plan, and every filter the site’s own search has — country, region, city, category,
      seniority, skills, work mode, salary, company, source and freshness.
    </p>
    <dl
      class="mt-10 grid gap-px overflow-hidden rounded-xl border border-border bg-border sm:grid-cols-2 lg:grid-cols-4"
    >
      {#each fields as f (f.name)}
        <div class="bg-background p-6">
          <dt class="flex items-center gap-2 font-medium">
            <f.icon class="size-4 text-muted-foreground" aria-hidden="true" />
            {f.name}
          </dt>
          <dd class="mt-2 text-sm leading-relaxed text-muted-foreground">{f.body}</dd>
        </div>
      {/each}
    </dl>
  </section>

  <JobsApiPricingComparison />

  <section class="border-t border-border py-14 sm:py-16">
    <h2 class="max-w-2xl text-2xl font-semibold tracking-tight sm:text-3xl">
      From first request to production in an afternoon.
    </h2>
    <ol class="mt-10 grid gap-8 md:grid-cols-3">
      {#each steps as s, i (s.title)}
        <li class="border-t-2 border-foreground pt-5">
          <h3 class="flex items-baseline gap-3 font-semibold">
            <span class="font-mono text-sm tabular-nums text-muted-foreground">{i + 1}</span>
            {s.title}
          </h3>
          <p class="mt-2 text-sm leading-relaxed text-muted-foreground">{s.body}</p>
        </li>
      {/each}
    </ol>

    <h3 class="mt-14 font-semibold">Read it the way your product works</h3>
    <div class="mt-4 grid gap-4 sm:grid-cols-2 lg:grid-cols-5">
      {#each channels as c (c.title)}
        <!-- eslint-disable svelte/no-navigation-without-resolve -- every channel href is built with resolve() above; the rule cannot see through the array -->
        <a
          href={c.href}
          class="group flex flex-col rounded-xl border border-border p-6 transition-colors hover:border-foreground/30 hover:bg-secondary/40"
        >
          <span class="flex items-center gap-2.5 font-semibold">
            <c.icon class="size-5 shrink-0 text-muted-foreground" aria-hidden="true" />
            {c.title}
          </span>
          <span class="mt-2 flex-1 text-sm leading-relaxed text-muted-foreground">{c.body}</span>
          <span class="mt-4 inline-flex items-center gap-1.5 text-sm font-medium">
            {c.cta}
            <ArrowRight class="size-4 transition-transform group-hover:translate-x-0.5" aria-hidden="true" />
          </span>
        </a><!-- eslint-enable svelte/no-navigation-without-resolve -->
      {/each}
    </div>
  </section>

  <section id="plans" class="scroll-mt-20 border-t border-border py-14 sm:py-16">
    {#if plans}
      <ApiPlans prices={plans.prices} initialInterval={variant ? 'month' : 'year'} />
    {:else}
      <p class="text-center text-muted-foreground">
        Plans are on the <a
          href={resolve('/pricing')}
          class="font-medium text-foreground underline-offset-4 hover:underline">pricing page</a
        >.
      </p>
    {/if}
  </section>

  <section class="border-t border-border py-14 sm:py-16">
    <h2 class="max-w-2xl text-2xl font-semibold tracking-tight sm:text-3xl">What a plan lets you do, in four lines.</h2>
    <ul class="mt-10 grid gap-x-10 gap-y-6 sm:grid-cols-2">
      {#each licence as l (l.lead)}
        <li class="flex gap-4 leading-relaxed text-muted-foreground">
          <l.icon class="mt-0.5 size-5 shrink-0 text-foreground" aria-hidden="true" />
          <span><span class="font-medium text-foreground">{l.lead}</span>{l.rest}</span>
        </li>
      {/each}
    </ul>
    <p class="mt-6 text-sm text-muted-foreground">
      <!-- eslint-disable svelte/no-navigation-without-resolve -- resolve() is applied; the rule cannot see through the appended section anchor -->
      The full text is the
      <a
        href={resolve('/terms') + '#data-licence'}
        class="font-medium text-foreground underline-offset-4 hover:underline">data licence</a
      ><!-- eslint-enable svelte/no-navigation-without-resolve --> in our terms.
    </p>
  </section>

  <section class="border-t border-border py-14 sm:py-16">
    <h2 class="max-w-2xl text-2xl font-semibold tracking-tight sm:text-3xl">Check our work before you buy.</h2>
    <div class="mt-10 grid gap-4 md:grid-cols-3">
      {#each proof as p (p.title)}
        <!-- eslint-disable svelte/no-navigation-without-resolve -- internal hrefs are built with resolve() above, the repository link is external -->
        <a
          href={p.href}
          rel={p.external ? 'noopener' : undefined}
          class="rounded-xl border border-border p-6 transition-colors hover:border-foreground/30 hover:bg-secondary/40"
        >
          <span class="flex items-center gap-2.5 font-semibold">
            <p.icon class="size-5 shrink-0 text-muted-foreground" aria-hidden="true" />
            {p.title}
          </span>
          <span class="mt-2 block text-sm leading-relaxed text-muted-foreground">{p.body}</span>
        </a><!-- eslint-enable svelte/no-navigation-without-resolve -->
      {/each}
    </div>
  </section>

  <section class="border-t border-border py-14 sm:py-16">
    <div class="grid gap-10 lg:grid-cols-3">
      <div>
        <h2 class="text-2xl font-semibold tracking-tight sm:text-3xl">Before you ask.</h2>
        <p class="mt-4 text-sm leading-relaxed text-muted-foreground">
          Something missing? Write to
          <a href="mailto:hello@freehire.me" class="font-medium text-foreground underline-offset-4 hover:underline"
            >hello@freehire.me</a
          >
          — we add features on request.
        </p>
      </div>
      <div class="flex flex-col divide-y divide-border border-y border-border lg:col-span-2">
        {#each JOBS_API_FAQ as item (item.question)}
          <details class="group py-4">
            <summary
              class="flex cursor-pointer list-none items-center justify-between gap-4 rounded-sm font-medium focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring [&::-webkit-details-marker]:hidden"
            >
              {item.question}
              <ChevronDown
                class="size-4 shrink-0 text-muted-foreground transition-transform group-open:rotate-180 motion-reduce:transition-none"
                aria-hidden="true"
              />
            </summary>
            <p class="mt-3 text-sm leading-relaxed text-muted-foreground">{item.answer}</p>
          </details>
        {/each}
      </div>
    </div>
  </section>

  <section class="py-14 sm:py-16">
    <div class="grid-bg relative overflow-hidden rounded-2xl border border-border px-6 py-14 text-center">
      <h2 class="text-balance text-2xl font-semibold tracking-tight sm:text-4xl">
        Your first request takes ten seconds.
      </h2>
      <p class="mx-auto mt-4 max-w-xl text-muted-foreground">
        No key, no card, no sales call. Paste it into a terminal, then take a plan when you ship.
      </p>
      <pre
        class="mx-auto mt-8 max-w-2xl overflow-x-auto rounded-lg border border-border bg-background px-4 py-3 text-left font-mono text-xs">{keylessCurl}</pre>
      <div class="mt-8 flex flex-wrap justify-center gap-3">
        <Button href="#plans" variant="primary" size="lg">Choose a plan</Button>
        <Button href={resolve('/my/integrations/api-keys')} variant="outline" size="lg">Your API keys</Button>
      </div>
    </div>
  </section>
</div>

<style>
  /* No paragraph on this page ends on a lone word. */
  .jobs-api :global(p),
  .jobs-api :global(li),
  .jobs-api :global(dd) {
    text-wrap: pretty;
  }

  /* Dotted hero background, faded toward the edges — the device /agents, /cli and the
     homepage heroes use, duplicated because component styles are scoped. */
  .grid-bg::before {
    content: '';
    position: absolute;
    inset: 0;
    z-index: -1;
    background-image: radial-gradient(var(--muted-foreground) 1px, transparent 1.2px);
    background-size: 22px 22px;
    opacity: 0.16;
    -webkit-mask-image: radial-gradient(ellipse 90% 75% at 25% 0%, currentColor 18%, transparent 80%);
    mask-image: radial-gradient(ellipse 90% 75% at 25% 0%, currentColor 18%, transparent 80%);
  }
</style>
