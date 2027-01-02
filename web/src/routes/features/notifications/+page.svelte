<script lang="ts">
  import { page } from '$app/state';
  import Seo from '#lib/components/Seo.svelte';
  import NotificationsLandingView from '#lib/components/NotificationsLandingView.svelte';
  import { faqPageJsonLd, jsonLdScript } from '#lib/seo.js';
  import { NOTIFICATIONS_FAQ } from '#lib/notificationsFaq.js';

  const canonical = $derived(`${page.url.origin}/features/notifications`);
  // The FAQ block and this payload render from the same NOTIFICATIONS_FAQ array, so the
  // structured data can never disagree with what the page shows.
  const jsonLd = $derived(jsonLdScript([faqPageJsonLd(NOTIFICATIONS_FAQ)]));
</script>

<Seo
  title="Notifications — job alerts and tracking nudges, on your channel | freehire"
  description="Daily job alerts for saved searches, faster with Pro, by email, Telegram or push. Plus tracking nudges and quiet hours."
  {canonical}
  {jsonLd}
/>

<div class="mx-auto w-full max-w-6xl px-4 py-6">
  <NotificationsLandingView />
</div>
