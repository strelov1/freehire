<script lang="ts">
  import { page } from '$app/state';
  import { AGENTS_FAQ } from '#lib/agentsFaq.js';
  import AgentsLandingView from '#lib/components/AgentsLandingView.svelte';
  import Seo from '#lib/components/Seo.svelte';
  import { breadcrumbJsonLd, faqPageJsonLd, jsonLdScript } from '#lib/seo.js';

  const origin = $derived(page.url.origin);
  const canonical = $derived(`${origin}/agents`);
  const jsonLd = $derived(
    jsonLdScript([
      faqPageJsonLd(AGENTS_FAQ),
      breadcrumbJsonLd([
        { name: 'freehire', url: `${origin}/` },
        { name: 'Agents', url: canonical },
      ]),
    ]),
  );
</script>

<Seo
  title="freehire for AI agents — MCP, CLI and Jobs API"
  description="Connect Claude, ChatGPT, Grok Build or Codex to tech jobs over MCP, use the CLI or build on the Jobs API. Free search, open source."
  {canonical}
  {jsonLd}
/>

<div class="mx-auto w-full max-w-6xl px-4 py-6">
  <AgentsLandingView />
</div>
