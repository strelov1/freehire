<script lang="ts">
  import { resolve } from '$app/paths';
  import { page } from '$app/state';
  import Seo from '#lib/components/Seo.svelte';
  import {
    ATS_PAGES,
    ATS_STARTERS,
    SITE_EXAMPLE,
    atsCta,
    atsDescription,
    atsFaq,
    atsHeading,
    atsLead,
    atsLimits,
    atsPagePath,
    atsQuery,
    atsSiteRows,
    atsSteps,
    atsTitle,
  } from '#lib/atsPages.js';
  import { locale } from '#lib/i18n/currentLocale.svelte.js';
  import { SOURCE_LOGO_DOMAINS, sourceLogoUrl } from '#lib/logo.js';
  import { breadcrumbJsonLd, faqPageJsonLd, jsonLdScript, listingRobots } from '#lib/seo.js';
  import { Breadcrumbs, Button, EntityLogo, SectionLabel, cn, tableVariants } from '#lib/ui/index.js';
  import { timeAgo } from '#lib/utils.js';
  import type { PageProps } from './$types';

  let { data }: PageProps = $props();

  const ats = $derived(data.ats);
  const figures = $derived(data.figures);
  const heading = $derived(atsHeading(ats, figures));
  const faq = $derived(atsFaq(ats, figures, page.url.host));
  const others = $derived(ATS_PAGES.filter((p) => p.source !== ats.source));

  // Every search link here is the platform's search plus filters, built in one place so the
  // call to action, the starters and the example cannot open different sources.
  const searchHref = (filters: Record<string, string> = {}) => `${resolve('/jobs')}?${atsQuery(ats, filters)}`;

  const origin = $derived(page.url.origin);
  const canonical = $derived(`${origin}${atsPagePath(ats.source)}`);
  // One trail for the visible breadcrumbs and the structured data, so they cannot differ.
  const trail = $derived([{ name: 'Sources', href: resolve('/sources') }, { name: `${ats.name} jobs` }]);
  const jsonLd = $derived(
    jsonLdScript([
      breadcrumbJsonLd([
        { name: 'freehire', url: `${origin}/` },
        ...trail.map((item) => ({ name: item.name, url: item.href ? `${origin}${item.href}` : canonical })),
      ]),
      faqPageJsonLd(faq),
    ]),
  );
  const table = tableVariants();
</script>

<Seo
  title="{atsTitle(ats)} | freehire"
  description={atsDescription(ats, figures)}
  {canonical}
  robots={listingRobots(figures.jobs ?? undefined)}
/>

<svelte:head>
  <!-- eslint-disable-next-line svelte/no-at-html-tags -- non-executable JSON-LD built by jsonLdScript, which escapes `<`; raw injection is the only way to emit a structured-data <script> -->
  {@html jsonLd}
</svelte:head>

<div class="mx-auto flex w-full max-w-4xl flex-col px-4 py-6">
  <Breadcrumbs items={trail} class="mb-4" />

  <!-- The answer first: how much one search covers, and how recently the boards were read. -->
  <section class="pb-12 pt-4">
    <SectionLabel text="Applicant tracking system" />
    <div class="mt-6 flex items-center gap-4">
      <!-- Decorative: the heading beside it names the same platform. -->
      <EntityLogo
        name={ats.name}
        src={sourceLogoUrl(ats.name, SOURCE_LOGO_DOMAINS[ats.source]) ?? undefined}
        shape="square"
        size="lg"
        class="shrink-0"
      />
      <h1 class="text-balance text-4xl font-semibold leading-tight tracking-tighter sm:text-5xl">{heading}</h1>
    </div>
    <p class="mt-6 max-w-2xl text-lg leading-relaxed text-muted-foreground">
      {atsLead(ats, figures)}
      {#if figures.lastRead}
        We last read {ats.aBoard} {timeAgo(figures.lastRead, locale())}.
      {/if}
    </p>
    <div class="mt-8 flex flex-wrap gap-3">
      <Button href={searchHref()} variant="cta" size="lg">{atsCta(ats, figures)}</Button>
      <Button href={resolve('/sources')} variant="ghost" size="lg">All sources</Button>
    </div>
    {#if figures.countedAt}
      <p class="mt-3 text-sm text-muted-foreground">
        Job count taken {timeAgo(figures.countedAt, locale())}, after removing duplicates. The search shows the current
        number.
      </p>
    {/if}

    <nav aria-labelledby="starters" class="mt-10">
      <h2 id="starters" class="text-sm font-semibold">Start from a filter</h2>
      <!-- eslint-disable svelte/no-navigation-without-resolve -- internal /jobs filter links; resolve()d base plus a query string, no dynamic route to resolve -->
      <ul class="mt-3 flex flex-wrap gap-2">
        {#each ATS_STARTERS as starter (starter.label)}
          <li>
            <a
              href={searchHref(starter.filters)}
              class="inline-flex rounded-full border border-border px-3 py-1 text-sm transition-colors hover:bg-accent"
              >{starter.label}</a
            >
          </li>
        {/each}
      </ul>
      <!-- eslint-enable svelte/no-navigation-without-resolve -->
    </nav>
  </section>

  <section class="border-t border-border py-12 sm:py-16">
    <SectionLabel text="How it works" />
    <h2 class="mt-6 text-3xl font-semibold tracking-tight">How freehire reads {ats.name}</h2>
    <ol class="mt-8 grid gap-4 sm:grid-cols-2">
      {#each atsSteps(ats, figures) as step (step.title)}
        <li class="rounded-xl border border-border p-6">
          <h3 class="font-semibold tracking-tight">{step.title}</h3>
          <p class="mt-2 text-sm leading-relaxed text-muted-foreground">{step.body}</p>
        </li>
      {/each}
    </ol>
  </section>

  <section class="border-t border-border py-12 sm:py-16">
    <SectionLabel text="Compared" />
    <h2 class="mt-6 text-3xl font-semibold tracking-tight">Instead of a Google site: search</h2>
    <p class="mt-3 max-w-2xl leading-relaxed text-muted-foreground">
      If you have been searching Google for
      <code class="font-mono text-sm text-foreground">site:{ats.hosts[0]} {SITE_EXAMPLE.terms}</code>, the closest
      search here is
      <!-- eslint-disable-next-line svelte/no-navigation-without-resolve -- internal /jobs filter link; resolve()d base plus a query string, no dynamic route to resolve -->
      <a href={searchHref(SITE_EXAMPLE.filters)} class="text-foreground underline underline-offset-4"
        >remote software engineer jobs on {ats.name}</a
      >.
    </p>
    <div class="mt-8 w-full overflow-x-auto rounded-lg border border-border">
      <table class={table.base()}>
        <thead class={table.thead()}>
          <tr class="border-b border-border">
            <th scope="col" class={table.th()}><span class="sr-only">Compared on</span></th>
            <th scope="col" class={table.th()}>Google site: search</th>
            <th scope="col" class={table.th()}>freehire</th>
          </tr>
        </thead>
        <tbody class={table.tbody()}>
          {#each atsSiteRows(ats, figures) as row (row.label)}
            <tr class="border-b border-border">
              <th scope="row" class={cn(table.td(), 'text-left text-sm font-medium')}>{row.label}</th>
              <td class={cn(table.td(), 'text-sm text-muted-foreground')}>{row.google}</td>
              <td class={cn(table.td(), 'text-sm')}>{row.freehire}</td>
            </tr>
          {/each}
        </tbody>
      </table>
    </div>
    <h3 class="mt-10 text-xl font-semibold tracking-tight">Where a Google search is better</h3>
    <p class="mt-3 max-w-2xl leading-relaxed text-muted-foreground">
      It can reach {ats.aBoard} we have not added yet. If you find one,
      <a href={resolve('/contribute')} class="text-foreground underline underline-offset-4">send us a link</a> to one of its
      jobs and we add the board.
    </p>
  </section>

  <section class="border-t border-border py-12 sm:py-16">
    <SectionLabel text="Limits" />
    <h2 class="mt-6 text-3xl font-semibold tracking-tight">What this search leaves out</h2>
    <ul class="mt-6 max-w-2xl list-disc space-y-3 pl-5 leading-relaxed text-muted-foreground">
      {#each atsLimits(ats, figures) as limit (limit)}
        <li>{limit}</li>
      {/each}
    </ul>
  </section>

  <!-- Every answer visible: the FAQPage data above is built from the same items. -->
  <section class="border-t border-border py-12 sm:py-16">
    <SectionLabel text="FAQ" />
    <h2 class="mt-6 text-3xl font-semibold tracking-tight">Questions people ask</h2>
    <dl class="mt-8 grid gap-px overflow-hidden rounded-xl border border-border bg-border sm:grid-cols-2">
      {#each faq as item (item.question)}
        <!-- An odd last answer spans both columns, so no empty cell shows the hairline background. -->
        <div class="bg-background p-6 sm:last:odd:col-span-2">
          <dt class="text-lg font-semibold tracking-tight">{item.question}</dt>
          <dd class="mt-2 text-sm leading-relaxed text-muted-foreground">{item.answer}</dd>
        </div>
      {/each}
    </dl>
  </section>

  <nav aria-labelledby="other-platforms" class="border-t border-border py-12">
    <h2 id="other-platforms" class="text-sm font-semibold">Other applicant tracking systems</h2>
    <ul class="mt-4 flex flex-wrap gap-x-6 gap-y-2 text-sm">
      {#each others as other (other.source)}
        <li>
          <a href={resolve('/sources/[source]', { source: other.source })} class="text-muted-foreground hover:underline"
            >{other.name} jobs</a
          >
        </li>
      {/each}
      <li><a href={resolve('/sources')} class="text-muted-foreground hover:underline">All sources</a></li>
    </ul>
  </nav>
</div>
