<script lang="ts">
  import { page } from '$app/state';
  import JobMap from '#lib/components/JobMap.svelte';
  import { siteOrigin } from '#lib/jobMap.js';

  // Served at /map and, through nginx and the client `reroute` hook, at the root of
  // map.freehire.me. Both addresses are one page; the canonical names the main site's.
  const canonical = $derived(`${siteOrigin(page.url.origin)}/map`);
  const description =
    'Open jobs on a world map: every city with its count of current postings, from millions of jobs freehire collects from employer career sites.';
</script>

<svelte:head>
  <title>Job map: open jobs by city — freehire</title>
  <meta name="description" content={description} />
  <link rel="canonical" href={canonical} />
  <meta property="og:title" content="Job map: open jobs by city — freehire" />
  <meta property="og:description" content={description} />
  <meta property="og:url" content={canonical} />
</svelte:head>

<h1 class="sr-only">Job map: open jobs by city</h1>
<JobMap />
