<script lang="ts">
  import { page } from '$app/state';
  import ContributeLandingView from '#lib/components/ContributeLandingView.svelte';
  import Seo from '#lib/components/Seo.svelte';

  const canonical = $derived(`${page.url.origin}/contribute`);
</script>

<Seo
  title="Contribute a board — help freehire cover the whole market"
  description="Spot a company freehire doesn't track? Paste its link on the site or send it to the bot. If the board is new, we crawl its jobs and give you points."
  {canonical}
/>

<div class="mx-auto w-full max-w-6xl px-4 py-6">
  <ContributeLandingView />
</div>
