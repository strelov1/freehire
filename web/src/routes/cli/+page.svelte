<script lang="ts">
  import { page } from '$app/state';
  import { CLI_REPO, MCP_REPO } from '#lib/cliLinks.js';
  import CliView from '#lib/components/CliView.svelte';
  import Seo from '#lib/components/Seo.svelte';
  import { breadcrumbJsonLd, jsonLdScript } from '#lib/seo.js';
  import { cliApplicationJsonLd } from '#lib/seoAppJsonLd.js';

  const origin = $derived(page.url.origin);
  const canonical = $derived(`${origin}/cli`);
  const jsonLd = $derived(
    jsonLdScript([
      cliApplicationJsonLd(origin, [CLI_REPO, MCP_REPO]),
      breadcrumbJsonLd([
        { name: 'freehire', url: `${origin}/` },
        { name: 'CLI', url: canonical },
      ]),
    ]),
  );
</script>

<Seo
  title="freehire CLI & MCP — search and track jobs from the terminal"
  description="A small Go CLI and MCP server for the freehire job API: an AI agent or a script can search, open and track jobs. One API key for both."
  {canonical}
  {jsonLd}
/>

<div class="mx-auto w-full max-w-6xl px-4 py-6">
  <CliView />
</div>
