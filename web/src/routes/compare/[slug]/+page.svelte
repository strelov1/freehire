<script lang="ts">
  import { resolve } from '$app/paths';
  import { page } from '$app/state';
  import Seo from '#lib/components/Seo.svelte';
  import CompareCta from '#lib/components/compare/CompareCta.svelte';
  import CompareDisclosure from '#lib/components/compare/CompareDisclosure.svelte';
  import CompareFaq from '#lib/components/compare/CompareFaq.svelte';
  import CompareFootnotes from '#lib/components/compare/CompareFootnotes.svelte';
  import CompareLegend from '#lib/components/compare/CompareLegend.svelte';
  import CompareMatrix from '#lib/components/compare/CompareMatrix.svelte';
  import CompareSources from '#lib/components/compare/CompareSources.svelte';
  import {
    COMPARE_TITLE,
    COST_WEEKS,
    RIVALS,
    ROW_KEYS,
    checkedLabel,
    comparePath,
    footnotes,
    freehireCells,
    money,
    ourText,
    searchCost,
    type PricePoint,
  } from '#lib/compare.js';
  import { breadcrumbJsonLd, faqPageJsonLd, jsonLdScript } from '#lib/seo.js';
  import { Breadcrumbs, SectionLabel, cn, tableVariants } from '#lib/ui/index.js';
  import type { PageProps } from './$types';

  let { data }: PageProps = $props();

  const rival = $derived(data.rival);
  const t = $derived(ourText(data.ours));
  const verdict = $derived(rival.verdict(t));
  const faq = $derived(rival.faq(t));
  const notes = $derived(footnotes(rival));
  const title = $derived(`freehire vs ${rival.name}`);

  const origin = $derived(page.url.origin);
  const canonical = $derived(`${origin}${comparePath(rival.slug)}`);
  // One trail for the visible breadcrumbs and the structured data, so they cannot differ.
  const trail = $derived([{ name: COMPARE_TITLE, href: resolve('/compare') }, { name: title }]);
  const jsonLd = $derived(
    jsonLdScript([
      breadcrumbJsonLd([
        { name: 'freehire', url: `${origin}/` },
        ...trail.map((item) => ({ name: item.name, url: item.href ? `${origin}${item.href}` : canonical })),
      ]),
      faqPageJsonLd(faq),
    ]),
  );

  const columns = $derived([
    { name: 'freehire', cells: freehireCells(data.ours, t) },
    { name: rival.name, cells: rival.cells, footnotes: { numbers: notes.numbers, anchor: 'source' } },
  ]);

  // What keeping each plan costs over a search, in whole billing periods. freehire's Pro
  // row needs its live prices; without them the row is left out and the note says where
  // the price is, rather than showing a number checkout might not charge.
  type CostRow = { label: string; amounts: (string | null)[]; sources?: string[] };
  const free = COST_WEEKS.map(() => money(0));
  const searchCosts = (prices: PricePoint[], currency?: string) =>
    COST_WEEKS.map((weeks) => {
      const cents = searchCost(prices, weeks);
      return cents == null ? null : money(cents, currency);
    });
  const costRows = $derived<CostRow[]>([
    { label: 'freehire, free plan', amounts: free },
    ...(data.ours.pro.length > 0
      ? [{ label: 'freehire Pro', amounts: searchCosts(data.ours.pro, data.ours.currency) }]
      : []),
    ...rival.costs.map((line) => ({
      label: line.label,
      amounts: line.free ? free : searchCosts(line.prices),
      sources: line.sources,
    })),
  ]);

  const others = $derived(RIVALS.filter((r) => r.slug !== rival.slug));
  const table = tableVariants();
</script>

<Seo title="{title}: features, prices and who each is for | freehire" description={rival.description} {canonical} />

<svelte:head>
  <!-- eslint-disable-next-line svelte/no-at-html-tags -- non-executable JSON-LD built by jsonLdScript, which escapes `<`; raw injection is the only way to emit a structured-data <script> -->
  {@html jsonLd}
</svelte:head>

<div class="mx-auto flex w-full max-w-6xl flex-col px-4 py-6">
  <Breadcrumbs items={trail} class="mb-4" />

  <!-- Verdict first: a reader who stops here should still leave knowing which to pick. -->
  <section class="pb-12 pt-4">
    <SectionLabel text="Comparison" />
    <h1 class="mt-6 max-w-3xl text-balance text-4xl font-semibold leading-tight tracking-tighter sm:text-5xl">
      {title}
    </h1>
    <p class="mt-6 max-w-2xl text-lg leading-relaxed text-muted-foreground">{verdict.short}</p>
    <div class="mt-8 grid gap-4 md:grid-cols-2">
      <div class="rounded-xl border border-border bg-card p-6">
        <h2 class="text-sm font-semibold">{rival.name}</h2>
        <p class="mt-2 leading-relaxed">{verdict.rival}</p>
      </div>
      <div class="rounded-xl border border-border bg-card p-6">
        <h2 class="text-sm font-semibold">freehire</h2>
        <p class="mt-2 leading-relaxed">{verdict.freehire}</p>
      </div>
    </div>
    <div class="mt-6">
      <CompareDisclosure subject={rival.name} />
    </div>
  </section>

  <section class="border-t border-border py-12 sm:py-16">
    <SectionLabel text="Side by side" />
    <h2 class="mt-6 text-3xl font-semibold tracking-tight">Feature by feature</h2>
    <div class="mt-6 flex flex-col gap-4">
      <CompareLegend />
      <CompareMatrix rows={[...ROW_KEYS]} {columns} />
    </div>
  </section>

  <section class="border-t border-border py-12 sm:py-16">
    <SectionLabel text="Differences" />
    <h2 class="mt-6 text-3xl font-semibold tracking-tight">What differs</h2>
    <div class="mt-8 grid gap-px overflow-hidden rounded-xl border border-border bg-border sm:grid-cols-2">
      {#each rival.differences(t) as d (d.title)}
        <div class="bg-background p-6">
          <h3 class="text-lg font-semibold tracking-tight">{d.title}</h3>
          <p class="mt-2 text-sm leading-relaxed text-muted-foreground">{d.body}</p>
        </div>
      {/each}
    </div>
  </section>

  <section class="border-t border-border py-12 sm:py-16">
    <SectionLabel text="Cost" />
    <h2 class="mt-6 text-3xl font-semibold tracking-tight">What a job search costs</h2>
    <div class="mt-8 w-full overflow-x-auto rounded-lg border border-border">
      <table class={table.base()}>
        <thead class={table.thead()}>
          <tr class="border-b border-border">
            <th scope="col" class={table.th()}>Plan</th>
            {#each COST_WEEKS as weeks (weeks)}
              <th scope="col" class={cn(table.th(), 'text-right')}>{weeks} weeks</th>
            {/each}
          </tr>
        </thead>
        <tbody class={table.tbody()}>
          {#each costRows as row (row.label)}
            <tr class="border-b border-border">
              <th scope="row" class={cn(table.td(), 'text-left text-sm font-medium')}>
                {row.label}
                {#if row.sources?.length}
                  <CompareFootnotes sources={row.sources} numbers={notes.numbers} anchor="source" />
                {/if}
              </th>
              {#each row.amounts as amount, i (i)}
                <td class={cn(table.td(), 'text-right tabular-nums')}>{amount ?? 'Not published'}</td>
              {/each}
            </tr>
          {/each}
        </tbody>
      </table>
    </div>
    <p class="mt-4 max-w-2xl text-sm leading-relaxed text-muted-foreground">
      Each amount is the cheapest way to keep that plan for the whole search, renewing as often as needed, in US dollars
      before tax. The plans do not include the same things; the feature table shows what each one covers.
      {#if data.ours.pro.length === 0}
        freehire Pro's current price is on <a href={resolve('/pricing')} class="underline">the pricing page</a>.
      {/if}
      {#if rival.costNote}{rival.costNote}{/if}
    </p>
  </section>

  <section class="border-t border-border py-12 sm:py-16">
    <SectionLabel text="Their strengths" />
    <h2 class="mt-6 text-3xl font-semibold tracking-tight">Where {rival.name} is better</h2>
    <ul class="mt-8 grid gap-4 md:grid-cols-3">
      {#each rival.rivalBetter as b (b.title)}
        <li class="rounded-xl border border-border p-6">
          <h3 class="font-semibold tracking-tight">{b.title}</h3>
          <p class="mt-2 text-sm leading-relaxed text-muted-foreground">{b.body}</p>
        </li>
      {/each}
    </ul>
    <h3 class="mt-12 text-xl font-semibold tracking-tight">Using both</h3>
    <p class="mt-3 max-w-2xl leading-relaxed text-muted-foreground">{rival.together}</p>
  </section>

  <section class="border-t border-border py-12 sm:py-16">
    <SectionLabel text="FAQ" />
    <h2 class="mt-6 text-3xl font-semibold tracking-tight">Questions people ask</h2>
    <div class="mt-8"><CompareFaq items={faq} /></div>
  </section>

  <section id="sources" class="scroll-mt-20 border-t border-border py-12 sm:py-16">
    <SectionLabel text="Sources" />
    <h2 class="mt-6 text-3xl font-semibold tracking-tight">Where the facts about {rival.name} come from</h2>
    <p class="mt-3 max-w-2xl text-sm leading-relaxed text-muted-foreground">
      We read every page on {checkedLabel()}. A date inside a note is the date that page gives. freehire's figures come
      from its live plans and catalogue.
    </p>
    <div class="mt-8"><CompareSources sources={notes.list} anchor="source" /></div>
  </section>

  <section class="border-t border-border py-12 sm:py-16">
    <CompareCta jobs={t.jobs} />
  </section>

  <nav aria-labelledby="other-comparisons" class="border-t border-border py-12">
    <h2 id="other-comparisons" class="text-sm font-semibold">Other comparisons</h2>
    <ul class="mt-4 flex flex-wrap gap-x-6 gap-y-2 text-sm">
      {#each others as other (other.slug)}
        <li>
          <a href={resolve('/compare/[slug]', { slug: other.slug })} class="text-muted-foreground hover:underline"
            >freehire vs {other.name}</a
          >
        </li>
      {/each}
      <li><a href={resolve('/compare')} class="text-muted-foreground hover:underline">All six side by side</a></li>
    </ul>
  </nav>
</div>
