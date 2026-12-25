<script lang="ts">
  import { page } from '$app/state';
  import { CATALOG_FALLBACK, compactFigure } from '#lib/catalogFigures.js';
  import HomeLandingView from '#lib/components/HomeLandingView.svelte';
  import Seo from '#lib/components/Seo.svelte';
  import { jsonLdScript, siteOrganizationJsonLd, websiteJsonLd } from '#lib/seo.js';
  import type { PageData } from './$types';

  let { data }: { data: PageData } = $props();

  const origin = $derived(page.url.origin);
  // What the site is (WebSite plus the search action, which names the feed's URL and
  // our own query parameter) and who publishes it (Organization). These describe the
  // site as a whole, so they belong on the URL search engines treat as the site — the
  // homepage. /about carries the same pair plus its FAQPage, because the visible FAQ
  // lives there; a repeated site-level entity is expected, an absent one is not.
  const jsonLd = $derived(jsonLdScript([websiteJsonLd(origin), siteOrganizationJsonLd(origin)]));
  // The live floor the hero shows, so the snippet a search engine quotes cannot fall behind
  // it. A zero is an absent measurement (see HomeLandingView), so it takes the fallback.
  const jobs = $derived(compactFigure(data.scale?.unique_open_jobs || null, CATALOG_FALLBACK.jobs));
</script>

<Seo
  title="freehire — the open-source search engine for tech jobs"
  description={`Search ${jobs} tech jobs straight from company career boards on the site, from your AI agent over MCP and the CLI, or through the Jobs API. Deduplicated, tagged by stack, seniority and location. Free search, open source.`}
  canonical="{origin}/"
/>

<svelte:head>
  <!-- eslint-disable-next-line svelte/no-at-html-tags -- non-executable JSON-LD built by jsonLdScript, which escapes `<`; raw injection is the only way to emit a structured-data <script> -->
  {@html jsonLd}
</svelte:head>

<!-- The same container every landing route here brings (/about, /cli,
     /features/*): `main` is a bare `flex-1` with no width or padding of its own, so a
     page that skips this one runs its copy from window edge to window edge. `py-6` is
     dropped: the hero measures itself against the viewport and adds its own vertical
     room, and a wrapper's padding on top of that pushes the fold. -->
<div class="mx-auto w-full max-w-6xl px-4">
  <HomeLandingView counts={data.counts} scale={data.scale} />
</div>
