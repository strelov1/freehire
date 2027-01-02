<script lang="ts">
  import { page } from '$app/state';
  import ForCompaniesView from '#lib/components/ForCompaniesView.svelte';
  import Seo from '#lib/components/Seo.svelte';
  import { FOR_COMPANIES_FAQ } from '#lib/forCompaniesFaq.js';
  import { breadcrumbJsonLd, faqPageJsonLd, jsonLdScript } from '#lib/seo.js';

  const origin = $derived(page.url.origin);
  const canonical = $derived(`${origin}/for-companies`);
  // The FAQ block and this payload render from the same FOR_COMPANIES_FAQ array, so
  // the structured data can never disagree with what the page shows.
  const jsonLd = $derived(
    jsonLdScript([
      faqPageJsonLd(FOR_COMPANIES_FAQ),
      breadcrumbJsonLd([
        { name: 'freehire', url: `${origin}/` },
        { name: 'For companies', url: canonical },
      ]),
    ]),
  );
</script>

<Seo
  title="List your job board — freehire for companies"
  description="Get your company's ATS board indexed by freehire for free. Add a board in one line or contribute an adapter. Roles you take down get closed."
  {canonical}
  {jsonLd}
/>

<div class="mx-auto w-full max-w-6xl px-4 py-6">
  <ForCompaniesView />
</div>
