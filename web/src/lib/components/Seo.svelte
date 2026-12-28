<script lang="ts">
  // Per-page document metadata: title, description, canonical, and Open
  // Graph / Twitter Card tags. One <Seo> per route; rendered server-side so
  // crawlers and link-preview bots get it in the initial HTML.
  import { page } from '$app/state';

  let {
    title,
    description,
    canonical,
    ogType = 'website',
    image,
    robots,
    jsonLd,
  }: {
    title: string;
    description?: string;
    canonical?: string;
    ogType?: string;
    // Absolute URL of a preview image. Pages with a page-specific card (a job or
    // company) pass their own; when absent the site-wide static brand image is
    // used, so every page emits a summary_large_image preview.
    image?: string;
    // Crawler directive, emitted only when a route asks for one — absent means the
    // default (indexable), which is what nearly every page wants. Routes that
    // suppress themselves conditionally build this with `listingRobots`.
    robots?: string;
    // A structured-data <script> built by `jsonLdScript`.
    jsonLd?: string;
  } = $props();

  const previewImage = $derived(image ?? `${page.url.origin}/og.png`);
</script>

<svelte:head>
  {#if jsonLd}
    <!-- eslint-disable-next-line svelte/no-at-html-tags -- non-executable JSON-LD built by jsonLdScript, which escapes `<`; raw injection is the only way to emit a structured-data <script> -->
    {@html jsonLd}
  {/if}
  <title>{title}</title>
  {#if description}
    <meta name="description" content={description} />
  {/if}
  {#if canonical}
    <link rel="canonical" href={canonical} />
    <meta property="og:url" content={canonical} />
  {/if}
  {#if robots}
    <meta name="robots" content={robots} />
  {/if}
  <meta property="og:title" content={title} />
  {#if description}
    <meta property="og:description" content={description} />
  {/if}
  <meta property="og:type" content={ogType} />
  <meta property="og:site_name" content="freehire" />
  <meta property="og:image" content={previewImage} />
  <meta property="og:image:type" content="image/png" />
  <meta property="og:image:width" content="1200" />
  <meta property="og:image:height" content="630" />
  <meta property="og:image:alt" content={title} />
  <meta name="twitter:card" content="summary_large_image" />
  <meta name="twitter:title" content={title} />
  {#if description}
    <meta name="twitter:description" content={description} />
  {/if}
  <meta name="twitter:image" content={previewImage} />
</svelte:head>
