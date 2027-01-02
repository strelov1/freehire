<script lang="ts">
  import { page } from '$app/state';
  import InboxLandingView from '#lib/components/InboxLandingView.svelte';
  import Seo from '#lib/components/Seo.svelte';
  import { INBOX_FAQ } from '#lib/inboxFaq.js';
  import { faqPageJsonLd, jsonLdScript } from '#lib/seo.js';

  const canonical = $derived(`${page.url.origin}/features/inbox`);
  // The FAQ block and this payload render from the same INBOX_FAQ array, so the
  // structured data can never disagree with what the page shows.
  const jsonLd = $derived(jsonLdScript([faqPageJsonLd(INBOX_FAQ)]));
</script>

<Seo
  title="Inbox — recruiter replies, sorted onto your board | freehire"
  description="freehire reads your job mail, tags rejections and invites, and moves the application forward. Use Gmail read-only or a freehire address."
  {canonical}
  {jsonLd}
/>

<div class="mx-auto w-full max-w-6xl px-4 py-6">
  <InboxLandingView />
</div>
