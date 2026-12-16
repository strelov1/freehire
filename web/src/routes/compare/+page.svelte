<script lang="ts">
  import { resolve } from '$app/paths';
  import { page } from '$app/state';
  import Seo from '#lib/components/Seo.svelte';
  import CompareCta from '#lib/components/compare/CompareCta.svelte';
  import CompareDisclosure from '#lib/components/compare/CompareDisclosure.svelte';
  import CompareFaq from '#lib/components/compare/CompareFaq.svelte';
  import CompareLegend from '#lib/components/compare/CompareLegend.svelte';
  import CompareMatrix, { type MatrixColumn } from '#lib/components/compare/CompareMatrix.svelte';
  import CompareSources from '#lib/components/compare/CompareSources.svelte';
  import {
    COMPARE_TITLE,
    HUB_PICKS,
    HUB_ROWS,
    RIVALS,
    comparePath,
    footnotes,
    freehireCells,
    hubFaq,
    ourText,
    rivalBySlug,
  } from '#lib/compare.js';
  import { breadcrumbJsonLd, collectionPageJsonLd, faqPageJsonLd, jsonLdScript } from '#lib/seo.js';
  import { SectionLabel } from '#lib/ui/index.js';
  import type { PageProps } from './$types';

  let { data }: PageProps = $props();

  const t = $derived(ourText(data.ours));
  const faq = $derived(hubFaq(t));
  // Each product numbers its own sources; the anchors keep the six lists apart.
  const rivals = $derived(RIVALS.map((rival) => ({ rival, notes: footnotes(rival), anchor: `source-${rival.slug}` })));
  const columns = $derived<MatrixColumn[]>([
    { name: 'freehire', cells: freehireCells(data.ours, t) },
    ...rivals.map(({ rival, notes, anchor }) => ({
      name: rival.name,
      href: comparePath(rival.slug),
      cells: rival.cells,
      footnotes: { numbers: notes.numbers, anchor },
    })),
  ]);

  const title = 'freehire compared with other job search tools';
  const description =
    'Compare freehire, Hiring Cafe, Simplify, Jobright, AIApply and SimpleApply: what each costs, what is free, which apply for you and which work in ChatGPT and Claude, with a source for every claim.';
  const origin = $derived(page.url.origin);
  const canonical = $derived(`${origin}${comparePath()}`);
  const jsonLd = $derived(
    jsonLdScript([
      breadcrumbJsonLd([
        { name: 'freehire', url: `${origin}/` },
        { name: COMPARE_TITLE, url: canonical },
      ]),
      collectionPageJsonLd(
        title,
        description,
        canonical,
        RIVALS.map((r) => ({ name: `freehire vs ${r.name}`, url: `${origin}${comparePath(r.slug)}` })),
      ),
      faqPageJsonLd(faq),
    ]),
  );
</script>

<Seo
  title="Compare job search tools: freehire vs Simplify, Jobright, AIApply and more | freehire"
  {description}
  {canonical}
/>

<svelte:head>
  <!-- eslint-disable-next-line svelte/no-at-html-tags -- non-executable JSON-LD built by jsonLdScript, which escapes `<`; raw injection is the only way to emit a structured-data <script> -->
  {@html jsonLd}
</svelte:head>

<div class="mx-auto flex w-full max-w-6xl flex-col px-4 py-6">
  <section class="pb-12 pt-8">
    <SectionLabel text={COMPARE_TITLE} />
    <h1 class="mt-6 max-w-3xl text-balance text-4xl font-semibold leading-tight tracking-tighter sm:text-5xl">
      How freehire compares with other job search tools
    </h1>
    <p class="mt-6 max-w-2xl text-lg leading-relaxed text-muted-foreground">
      This page compares six tools that find jobs or apply to them: what each costs, what you get without paying and who
      each one suits best. Some of them do something better than freehire, and the pages say what.
    </p>
    <div class="mt-6"><CompareDisclosure subject="the other products" /></div>
  </section>

  <!-- The short version: a need, the tool that serves it best, and the page that argues it. -->
  <section class="border-t border-border py-12 sm:py-16">
    <SectionLabel text="The short version" />
    <h2 class="mt-6 text-3xl font-semibold tracking-tight">Which one fits what you need</h2>
    <ul class="mt-8 divide-y divide-border rounded-xl border border-border">
      {#each HUB_PICKS as pick (pick.need)}
        <li class="flex flex-col gap-1 p-4 sm:flex-row sm:items-baseline sm:justify-between sm:gap-6 sm:px-6">
          <span class="text-muted-foreground">{pick.need}</span>
          <span class="flex shrink-0 items-baseline gap-3">
            <span class="font-semibold">{pick.pick}</span>
            {#if pick.slug}
              <a href={resolve('/compare/[slug]', { slug: pick.slug })} class="text-sm text-muted-foreground underline"
                >freehire vs {rivalBySlug(pick.slug)?.name}</a
              >
            {/if}
          </span>
        </li>
      {/each}
    </ul>
  </section>

  <section class="border-t border-border py-12 sm:py-16">
    <SectionLabel text="Side by side" />
    <h2 class="mt-6 text-3xl font-semibold tracking-tight">All six at a glance</h2>
    <p class="mt-3 max-w-2xl text-sm leading-relaxed text-muted-foreground">
      This table keeps to the essentials. Each product's own page also compares alerts, tracking, CV tailoring,
      interview help and ghost jobs.
    </p>
    <div class="mt-6 flex flex-col gap-4">
      <CompareLegend />
      <CompareMatrix rows={HUB_ROWS} {columns} wide />
    </div>
  </section>

  <section class="border-t border-border py-12 sm:py-16">
    <SectionLabel text="One by one" />
    <h2 class="mt-6 text-3xl font-semibold tracking-tight">freehire against each</h2>
    <ul class="mt-8 grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
      {#each RIVALS as rival (rival.slug)}
        <li class="flex flex-col gap-2 rounded-xl border border-border p-6">
          <h3 class="font-semibold tracking-tight">
            <a href={resolve('/compare/[slug]', { slug: rival.slug })} class="hover:underline"
              >freehire vs {rival.name}</a
            >
          </h3>
          <p class="text-sm leading-relaxed text-muted-foreground">{rival.summary}</p>
        </li>
      {/each}
    </ul>
  </section>

  <section class="border-t border-border py-12 sm:py-16">
    <SectionLabel text="FAQ" />
    <h2 class="mt-6 text-3xl font-semibold tracking-tight">Questions people ask</h2>
    <div class="mt-8"><CompareFaq items={faq} /></div>
  </section>

  <section id="sources" class="scroll-mt-20 border-t border-border py-12 sm:py-16">
    <SectionLabel text="Sources" />
    <h2 class="mt-6 text-3xl font-semibold tracking-tight">Where the facts come from</h2>
    <p class="mt-3 max-w-2xl text-sm leading-relaxed text-muted-foreground">
      Each product's sources are numbered as in the table. freehire's figures come from its live plans and catalogue.
    </p>
    <div class="mt-8 grid gap-10 lg:grid-cols-2">
      {#each rivals as { rival, notes, anchor } (rival.slug)}
        <div>
          <h3 class="mb-4 font-semibold tracking-tight">{rival.name}</h3>
          <CompareSources sources={notes.list} {anchor} />
        </div>
      {/each}
    </div>
  </section>

  <section class="border-t border-border py-12 sm:py-16">
    <CompareCta jobs={t.jobs} />
  </section>
</div>
