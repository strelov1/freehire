<script lang="ts">
  import { page } from '$app/state';
  import ReferralsLandingView from '#lib/components/ReferralsLandingView.svelte';
  import Seo from '#lib/components/Seo.svelte';
  import { REFERRALS_FAQ } from '#lib/referralsFaq.js';
  import { faqPageJsonLd, jsonLdScript } from '#lib/seo.js';

  const canonical = $derived(`${page.url.origin}/features/referrals`);
  // The FAQ block and this payload render from the same REFERRALS_FAQ array, so the
  // structured data can never disagree with what the page shows.
  const jsonLd = $derived(jsonLdScript([faqPageJsonLd(REFERRALS_FAQ)]));
</script>

<Seo
  title="Get referred — warm intros over cold applies | freehire"
  description="Ask a verified insider to refer you, anonymously and free, or offer to refer good people into your own company."
  {canonical}
  {jsonLd}
/>

<div class="mx-auto w-full max-w-6xl px-4 py-6">
  <ReferralsLandingView />
</div>
