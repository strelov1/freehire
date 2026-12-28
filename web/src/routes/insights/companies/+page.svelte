<script lang="ts">
  import { page } from '$app/state';
  import { resolve } from '$app/paths';
  import Seo from '#lib/components/Seo.svelte';
  import { breadcrumbJsonLd, datasetJsonLd, jsonLdScript } from '#lib/seo.js';
  import { growthTone } from '#lib/insights.js';
  import { Table } from '#lib/ui/index.js';
  import type { InsightCompany } from '#lib/api.js';
  import type { PageData } from './$types';

  let { data }: { data: PageData } = $props();

  const origin = $derived(page.url.origin);
  const canonical = $derived(`${origin}/insights/companies`);
  const title = 'Company Hiring Signal · freehire';
  const description =
    'Which companies are ramping up or slowing down hiring — ranked by the 30-day change in their number of open jobs across the freehire catalogue.';
  const updated = $derived(new Date().toLocaleDateString('en-US', { year: 'numeric', month: 'long', day: 'numeric' }));
  const jsonLd = $derived(
    jsonLdScript([
      datasetJsonLd('Company hiring signal', description, canonical, origin),
      breadcrumbJsonLd([
        { name: 'freehire', url: `${origin}/` },
        { name: 'Insights', url: `${origin}/insights` },
        { name: 'Companies', url: canonical },
      ]),
    ]),
  );
</script>

<Seo {title} {description} {canonical} {jsonLd} />

{#snippet board(heading: string, blurb: string, rows: InsightCompany[])}
  <section class="rounded-lg border border-border p-4 sm:p-5">
    <h2 class="text-lg font-semibold text-foreground">{heading}</h2>
    <p class="mt-0.5 text-xs text-muted-foreground">{blurb}</p>
    {#if rows.length === 0}
      <p class="mt-4 text-sm text-muted-foreground">Not enough data yet.</p>
    {:else}
      <Table class="mt-3">
        {#snippet header()}
          <tr class="border-b border-border text-muted-foreground">
            <th class="py-2 pr-3 text-left font-medium">Company</th>
            <th class="py-2 pr-3 text-right font-medium">Open</th>
            <th class="py-2 text-right font-medium">30-day</th>
          </tr>
        {/snippet}
        {#each rows as c, i (c.company_slug)}
          <tr class="border-b border-border">
            <td class="py-2 pr-3">
              <span class="mr-1.5 tabular-nums text-muted-foreground">{i + 1}.</span>
              <a
                href={resolve('/companies/[slug]', { slug: c.company_slug })}
                class="font-medium text-foreground hover:text-brand-strong hover:underline"
              >
                {c.company_name}
              </a>
            </td>
            <td class="py-2 pr-3 text-right tabular-nums text-foreground">
              {c.open_now.toLocaleString('en-US')}
            </td>
            <td class="py-2 text-right font-medium tabular-nums {growthTone(c.growth_30d)}">
              {c.growth_30d > 0 ? '+' : ''}{c.growth_30d.toLocaleString('en-US')}
            </td>
          </tr>
        {/each}
      </Table>
    {/if}
  </section>
{/snippet}

<div class="mx-auto w-full max-w-4xl px-4 py-8">
  <nav class="text-sm text-muted-foreground">
    <a href={resolve('/insights')} class="hover:underline">Insights</a>
    <span class="mx-1">/</span>
    <span class="text-foreground">Companies</span>
  </nav>

  <h1 class="mt-3 text-3xl font-bold tracking-tight text-foreground">Company Hiring Signal</h1>
  <p class="mt-3 text-lg text-muted-foreground">{description}</p>
  <p class="mt-1 text-sm text-muted-foreground">
    Change is the difference between open jobs now and 30 days ago. Refreshed daily; also on the
    <a href={resolve('/docs/api')} class="text-brand-strong hover:underline">open API</a>.
    <span class="text-muted-foreground">Updated {updated}.</span>
  </p>

  <div class="mt-8 grid gap-4 md:grid-cols-2">
    {@render board('Ramping up', 'Biggest 30-day increase in open jobs', data.ramping)}
    {@render board('Slowing down', 'Biggest 30-day decrease in open jobs', data.freezing)}
  </div>
</div>
