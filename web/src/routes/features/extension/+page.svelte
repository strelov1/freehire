<script lang="ts">
  import { page } from '$app/state';
  import Seo from '#lib/components/Seo.svelte';
  import ExtensionLandingView from '#lib/components/ExtensionLandingView.svelte';
  import { EXTENSION_FAQ } from '#lib/extensionFaq.js';
  import { EXTENSION_FIREFOX_URL, EXTENSION_STORE_URL } from '#lib/extensionLinks.js';
  import { breadcrumbJsonLd, faqPageJsonLd, jsonLdScript } from '#lib/seo.js';
  import { extensionApplicationJsonLd } from '#lib/seoAppJsonLd.js';

  const origin = $derived(page.url.origin);
  const canonical = $derived(`${origin}/features/extension`);
  // The FAQ block and this payload render from the same EXTENSION_FAQ array, and the
  // install link from the same constant the buttons use, so the structured data
  // cannot disagree with what the page shows.
  const jsonLd = $derived(
    jsonLdScript([
      extensionApplicationJsonLd(origin, [EXTENSION_STORE_URL, EXTENSION_FIREFOX_URL]),
      faqPageJsonLd(EXTENSION_FAQ),
      breadcrumbJsonLd([
        { name: 'freehire', url: `${origin}/` },
        { name: 'Browser extension', url: canonical },
      ]),
    ]),
  );
</script>

<Seo
  title="freehire for Chrome and Firefox — a job-application agent in the side panel"
  description="Fills Greenhouse, Lever, Workday, Ashby and other application forms from your profile, and scores the job against your CV. You press Submit."
  {canonical}
  {jsonLd}
/>

<div class="mx-auto w-full max-w-6xl px-4 py-6">
  <ExtensionLandingView />
</div>
