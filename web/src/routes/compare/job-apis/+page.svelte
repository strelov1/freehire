<script lang="ts">
  import { resolve } from '$app/paths';
  import { page } from '$app/state';
  import Seo from '#lib/components/Seo.svelte';
  import CompareDisclosure from '#lib/components/compare/CompareDisclosure.svelte';
  import CompareFaq from '#lib/components/compare/CompareFaq.svelte';
  import CompareLegend from '#lib/components/compare/CompareLegend.svelte';
  import CompareMatrix, { type MatrixColumn } from '#lib/components/compare/CompareMatrix.svelte';
  import CompareSources from '#lib/components/compare/CompareSources.svelte';
  import { COMPARE_TITLE, comparePath, numberSources, ourText } from '#lib/compare.js';
  import {
    API_ROWS,
    API_ROW_LABEL,
    JOB_APIS,
    JOB_APIS_CHECKED,
    JOB_APIS_SLUG,
    OTHERS_BETTER,
    REMOTE_FEEDS,
    apiFootnotes,
    freehireApiCells,
    jobApisFaq,
  } from '#lib/compare/jobApis.js';
  import { breadcrumbJsonLd, faqPageJsonLd, jsonLdScript } from '#lib/seo.js';
  import { Button, SectionLabel } from '#lib/ui/index.js';
  import type { PageProps } from './$types';

  let { data }: PageProps = $props();

  const t = $derived(ourText(data.ours));
  const faq = $derived(jobApisFaq(data.prices, t));
  const apis = JOB_APIS.map((api) => ({ api, notes: apiFootnotes(api), anchor: `source-${api.id}` }));
  const feeds = numberSources([], Object.fromEntries(REMOTE_FEEDS.map((source) => [source.url, source])));
  const columns = $derived<MatrixColumn[]>([
    { name: 'freehire', cells: freehireApiCells(data.prices, t) },
    ...apis.map(({ api, notes, anchor }) => ({
      name: api.name,
      cells: api.cells,
      footnotes: { numbers: notes.numbers, anchor },
    })),
  ]);

  const title = 'Job posting APIs compared: price, free tier, sources and licence';
  const description =
    'freehire, Fantastic.jobs, TheirStack, Techmap, Coresignal and Adzuna side by side: what each job API costs, what is free, where its jobs come from and whether you may show them on your own site.';
  const origin = $derived(page.url.origin);
  const canonical = $derived(`${origin}${comparePath(JOB_APIS_SLUG)}`);
  const jsonLd = $derived(
    jsonLdScript([
      breadcrumbJsonLd([
        { name: 'freehire', url: `${origin}/` },
        { name: COMPARE_TITLE, url: `${origin}${comparePath()}` },
        { name: 'Job APIs', url: canonical },
      ]),
      faqPageJsonLd(faq),
    ]),
  );
</script>

<Seo title="{title} | freehire" {description} {canonical} {jsonLd} />

<div class="mx-auto flex w-full max-w-6xl flex-col px-4 py-6">
  <section class="pb-12 pt-8">
    <SectionLabel text={COMPARE_TITLE} />
    <h1 class="mt-6 max-w-3xl text-balance text-4xl font-semibold leading-tight tracking-tighter sm:text-5xl">
      Job posting APIs compared
    </h1>
    <p class="mt-6 max-w-2xl text-lg leading-relaxed text-muted-foreground">
      Six APIs that return job postings, for a job board, a product or a side project: what you get free, what it costs,
      where the jobs come from and whether you may show them to your own users.
    </p>
    <div class="mt-6"><CompareDisclosure subject="the other APIs" checked={JOB_APIS_CHECKED} /></div>
    <div class="mt-6 flex flex-wrap gap-3">
      <Button href={resolve('/jobs-api')} variant="primary" size="lg">Try the freehire API</Button>
      <Button href={resolve('/docs/api')} variant="ghost" size="lg">API reference</Button>
    </div>
  </section>

  <section class="border-t border-border py-12 sm:py-16">
    <SectionLabel text="Side by side" />
    <h2 class="mt-6 text-3xl font-semibold tracking-tight">Six job APIs at a glance</h2>
    <div class="mt-6 flex flex-col gap-4">
      <CompareLegend />
      <CompareMatrix rows={[...API_ROWS]} labels={API_ROW_LABEL} {columns} wide />
    </div>
  </section>

  <section class="border-t border-border py-12 sm:py-16">
    <SectionLabel text="Where another is better" />
    <h2 class="mt-6 text-3xl font-semibold tracking-tight">Pick something else if you need</h2>
    <ul class="mt-8 divide-y divide-border rounded-xl border border-border">
      {#each OTHERS_BETTER as other (other.need)}
        <li class="flex flex-col gap-1 p-4 sm:flex-row sm:items-baseline sm:justify-between sm:gap-6 sm:px-6">
          <span class="text-muted-foreground">{other.need}</span>
          <span class="shrink-0 font-semibold">{other.pick}</span>
        </li>
      {/each}
    </ul>
  </section>

  <section class="border-t border-border py-12 sm:py-16">
    <SectionLabel text="Try it" />
    <h2 class="mt-6 text-3xl font-semibold tracking-tight">One request, no key</h2>
    <pre class="mt-6 overflow-x-auto rounded-lg border border-border bg-secondary/40 p-4 text-sm"><code
        >curl "{origin}/api/v1/jobs/search?q=golang&work_mode=remote&limit=5"</code
      ></pre>
    <p class="mt-3 max-w-2xl text-sm leading-relaxed text-muted-foreground">
      Without a plan this is for personal and non-commercial use.
      <a href={resolve('/jobs-api')} class="underline">See the plans</a> to put the postings in a product.
    </p>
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
      Each API's sources are numbered as in the table. freehire's figures come from its live plans and catalogue.
    </p>
    <div class="mt-8 grid gap-10 lg:grid-cols-2">
      {#each apis as { api, notes, anchor } (api.id)}
        <div>
          <h3 class="mb-4 font-semibold tracking-tight">{api.name}</h3>
          <CompareSources sources={notes.list} {anchor} />
        </div>
      {/each}
      <div>
        <h3 class="mb-4 font-semibold tracking-tight">Free remote-job feeds</h3>
        <CompareSources sources={feeds.list} anchor="source-remote" />
      </div>
    </div>
  </section>
</div>
