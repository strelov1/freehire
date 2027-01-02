<script lang="ts">
  import { page } from '$app/state';
  import Seo from '#lib/components/Seo.svelte';
  import TailorLandingView from '#lib/components/TailorLandingView.svelte';
  import { faqPageJsonLd, jsonLdScript } from '#lib/seo.js';
  import { TAILOR_FAQ } from '#lib/tailorFaq.js';
  import type { PageData } from './$types';

  const { data }: { data: PageData } = $props();

  const canonical = $derived(`${page.url.origin}/features/tailor`);
  // The FAQ block and this payload render from the same TAILOR_FAQ array, so the
  // structured data can never disagree with what the page shows.
  const jsonLd = $derived(jsonLdScript([faqPageJsonLd(TAILOR_FAQ)]));
</script>

<Seo
  title="CV tailoring — your CV rewritten for each job, nothing made up | freehire"
  description="freehire tailors your CV to one vacancy, asks about what your history doesn't support and shows the match rising. ATS-readable PDF, in Pro."
  {canonical}
  {jsonLd}
/>

<div class="mx-auto w-full max-w-6xl px-4 py-6">
  <TailorLandingView price={data.price} />
</div>
