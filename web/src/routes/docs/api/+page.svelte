<script lang="ts">
  // The external API reference: server-rendered by +page.server.ts
  // (renderApiReferenceToString) for real content on the initial response, then
  // hydrated client-side via ScalarReference with the identical config (minus how
  // the spec reaches each side — see scalarConfig.ts). Scalar owns all
  // navigation/search/try-it; this file only supplies the page's SEO metadata and a
  // pointer to /docs/api.md (web/static/docs/, written by gen-api-docs.mjs): the inline
  // spec comes before the first paragraph here, so a fetch tool that cuts the page short
  // reads only the sidebar, while that file is small enough to read whole.
  // The session-cookie-only surface lives at /docs/api/internal instead — see
  // internal/+page.svelte and the "External vs internal endpoints" section this
  // page's own spec carries.
  import { page } from '$app/state';
  import ScalarReference from '#lib/components/ScalarReference.svelte';
  import Seo from '#lib/components/Seo.svelte';
  import { scalarConfigFromUrl } from '#lib/docs/scalarConfig.js';
  import { breadcrumbJsonLd, jsonLdScript } from '#lib/seo.js';
  import { webApiJsonLd } from '#lib/seoAppJsonLd.js';

  let { data } = $props();

  const origin = $derived(page.url.origin);
  const canonical = $derived(`${origin}/docs/api`);
  const jsonLd = $derived(
    jsonLdScript([
      webApiJsonLd(origin),
      breadcrumbJsonLd([
        { name: 'freehire', url: `${origin}/` },
        { name: 'API reference', url: canonical },
      ]),
    ]),
  );
</script>

<Seo
  title="freehire API reference — query jobs by filters"
  description="The freehire HTTP API: a read-first, open endpoint set over the job catalogue. Search and filter jobs by seniority, skills, region, salary and more, read companies, and track applications with an API key."
  {canonical}
/>

<svelte:head>
  <!-- eslint-disable-next-line svelte/no-at-html-tags -- non-executable JSON-LD built by jsonLdScript, which escapes `<`; raw injection is the only way to emit a structured-data <script> -->
  {@html jsonLd}
  <link rel="alternate" type="text/markdown" href={`${origin}/docs/api.md`} />
</svelte:head>

<p class="px-4 pt-4 text-sm text-muted-foreground">
  For scripts and AI agents: the search part of this reference as one short Markdown file,
  <a
    href={`${origin}/docs/api.md`}
    rel="external"
    class="font-medium text-foreground underline-offset-4 hover:underline"
  >
    freehire.me/docs/api.md
  </a>.
</p>

<ScalarReference scalarHtml={data.scalarHtml} config={scalarConfigFromUrl} />
