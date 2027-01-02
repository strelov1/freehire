<script lang="ts">
  import { page } from '$app/state';
  import Seo from '#lib/components/Seo.svelte';
  import TrackingLandingView from '#lib/components/TrackingLandingView.svelte';
  import { faqPageJsonLd, jsonLdScript } from '#lib/seo.js';
  import { TRACKING_FAQ } from '#lib/trackingFaq.js';

  const canonical = $derived(`${page.url.origin}/features/tracking`);
  // The FAQ block and this payload render from the same TRACKING_FAQ array, so the
  // structured data can never disagree with what the page shows.
  const jsonLd = $derived(jsonLdScript([faqPageJsonLd(TRACKING_FAQ)]));
</script>

<Seo
  title="Job application tracking — one board, from Preparing to Offer | freehire"
  description="Track applications on a board, list, funnel or calendar. Employer silence is counted in days, and recruiter replies move cards themselves."
  {canonical}
  {jsonLd}
/>

<div class="mx-auto w-full max-w-6xl px-4 py-6">
  <TrackingLandingView />
</div>
