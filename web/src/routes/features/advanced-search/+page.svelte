<script lang="ts">
  import { page } from '$app/state';
  import Seo from '#lib/components/Seo.svelte';
  import AdvancedSearchLandingView from '#lib/components/AdvancedSearchLandingView.svelte';
  import { breadcrumbJsonLd, faqPageJsonLd, jsonLdScript } from '#lib/seo.js';
  import { ADVANCED_SEARCH_FAQ } from '#lib/advancedSearchFaq.js';

  const origin = $derived(page.url.origin);
  const canonical = $derived(`${origin}/features/advanced-search`);
  const jsonLd = $derived(
    jsonLdScript([
      faqPageJsonLd(ADVANCED_SEARCH_FAQ),
      breadcrumbJsonLd([
        { name: 'freehire', url: `${origin}/` },
        { name: 'Advanced search', url: canonical },
      ]),
    ]),
  );
</script>

<Seo
  title="Advanced job search — filters, exclusions and saved alerts | freehire"
  description="Twenty filters to include or exclude: role, skills, seniority, region, salary and more. Save a search as an alert, or run it from the API and CLI."
  {canonical}
  {jsonLd}
/>

<div class="mx-auto w-full max-w-6xl px-4 py-6">
  <AdvancedSearchLandingView />
</div>
