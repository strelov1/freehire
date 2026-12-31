<script lang="ts">
  import { resolve } from '$app/paths';
  import { page } from '$app/state';
  import Seo from '#lib/components/Seo.svelte';
  import SourceCatalog from '#lib/components/SourceCatalog.svelte';
  import { BYTEFUL_URL } from '#lib/sponsorLinks.js';
  import type { PageData } from './$types';

  let { data }: { data: PageData } = $props();

  const canonical = $derived(`${page.url.origin}/sources`);
</script>

<Seo
  title="Sources — freehire"
  description="Every source freehire reads: applicant tracking systems, job aggregators and company career pages, with how many jobs each carries and when we last read it."
  {canonical}
/>

<div class="mx-auto w-full max-w-4xl px-4 py-10 sm:py-14">
  <header class="mb-10">
    <p class="font-mono text-xs text-muted-foreground">// sources</p>
    <h1 class="mt-4 text-4xl font-semibold tracking-tighter sm:text-5xl">Where the jobs come from.</h1>
    <p class="mt-4 max-w-2xl text-lg leading-relaxed text-muted-foreground">
      Every place we read postings from, what each one currently carries, and when we last read it. For aggregators we
      also show how much of what they carry we had already found at the employer's own applicant tracking system.
    </p>
    <p class="mt-3 max-w-2xl text-sm leading-relaxed text-muted-foreground">
      Job counts are the de-duplicated figures search itself shows, so a source's number and the search it links to
      agree. Crawl health in more detail lives on
      <a href={resolve('/status')} class="underline underline-offset-4">the status page</a>.
    </p>
  </header>

  <!-- Our proxy sponsor, as a thin strip above the catalog search: this is the page about
       how we read the sources, and the crawl reaches them through Byteful's proxies. -->
  <!-- eslint-disable svelte/no-navigation-without-resolve -- external sponsor site opened in a new tab; not an internal route -->
  <a
    href={BYTEFUL_URL}
    target="_blank"
    rel="noopener sponsored"
    class="mb-6 flex flex-col gap-2 rounded-lg border border-border px-4 py-2.5 text-sm text-muted-foreground transition-colors hover:bg-muted sm:flex-row sm:items-center sm:gap-4"
  >
    <span class="flex shrink-0 items-center gap-2">
      <span class="text-xs">Sponsored by</span>
      <img src="/brands/byteful.svg" alt="Byteful" width="74" height="20" class="h-5 w-auto dark:hidden" />
      <img src="/brands/byteful-dark.svg" alt="Byteful" width="74" height="20" class="hidden h-5 w-auto dark:block" />
    </span>
    <span class="min-w-0 flex-1">Ethical proxies for scraping and AI automation.</span>
    <span
      class="shrink-0 self-start rounded-md border border-dashed border-primary px-2 py-0.5 text-xs text-foreground sm:self-auto"
    >
      <b class="font-mono">FREEHIRE10</b>: 10% off
    </span>
    <span class="shrink-0 font-medium text-foreground">Get proxies →</span>
  </a><!-- eslint-enable svelte/no-navigation-without-resolve -->

  <SourceCatalog sources={data.sources} />

  <p class="mt-10 max-w-2xl text-xs leading-relaxed text-muted-foreground">
    Place names and coordinates:
    <a class="underline underline-offset-4" href="https://www.geonames.org/" rel="noopener">GeoNames</a>, licensed under
    <a class="underline underline-offset-4" href="https://creativecommons.org/licenses/by/4.0/" rel="noopener">
      CC BY 4.0
    </a>. The jobs map's city table is derived from it: cities over 15,000 people and capitals, coordinates rounded,
    alternate names kept only for cities over 500,000. Metro areas:
    <a
      class="underline underline-offset-4"
      href="https://human-settlement.emergency.copernicus.eu/ghs_fua.php"
      rel="noopener"
    >
      GHS Functional Urban Areas
    </a>, European Commission JRC (CC BY 4.0).
  </p>
</div>
