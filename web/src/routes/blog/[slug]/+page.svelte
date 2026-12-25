<script lang="ts">
  import { page } from '$app/state';
  import { resolve } from '$app/paths';
  import Seo from '#lib/components/Seo.svelte';
  import { faqPageJsonLd, jsonLdScript } from '#lib/seo.js';
  import { articleJsonLd } from '#lib/seoAppJsonLd.js';
  import type { PageData } from './$types';

  let { data }: { data: PageData } = $props();

  const canonical = $derived(`${page.url.origin}/blog/${data.meta.slug}`);
  const ogImage = $derived(`${page.url.origin}/blog/${data.meta.slug}/og.png`);
  // A post's FAQ renders under the body and feeds the FAQPage JSON-LD from the same
  // frontmatter list, so the structured data can never disagree with what the page shows.
  // A post without one keeps the single Article object it always had.
  const faq = $derived(data.meta.faq ?? []);
  const jsonLd = $derived.by(() => {
    const article = articleJsonLd(data.meta, page.url.origin);
    return jsonLdScript(faq.length > 0 ? [article, faqPageJsonLd(faq)] : article);
  });

  // The compiled mdsvex body component, passed through from the universal load.
  const Body = $derived(data.component);

  // UTC so a date-only frontmatter value renders as itself, not shifted a day by
  // the viewer's timezone (mirrors the OG card).
  const dateFmt = new Intl.DateTimeFormat('en-US', { dateStyle: 'long', timeZone: 'UTC' });
  const formatDate = (iso: string) => dateFmt.format(new Date(iso));
</script>

<Seo
  title="{data.meta.title} · freehire"
  description={data.meta.summary}
  {canonical}
  ogType="article"
  image={ogImage}
/>

<svelte:head>
  <!-- eslint-disable-next-line svelte/no-at-html-tags -- non-executable JSON-LD built by jsonLdScript, which escapes `<`; raw injection is the only way to emit a structured-data <script> -->
  {@html jsonLd}
</svelte:head>

<div class="mx-auto w-full max-w-3xl px-4 py-6">
  <a href={resolve('/blog')} class="text-sm text-muted-foreground hover:text-foreground"> ← Blog </a>

  <article class="mt-4">
    <header class="mb-6">
      <div class="mb-2 flex items-center gap-2 text-xs text-muted-foreground">
        <span class="rounded-full border border-border px-2 py-0.5 font-medium">
          {data.meta.type}
        </span>
        <time datetime={data.meta.date}>{formatDate(data.meta.date)}</time>
      </div>
      <h1 class="text-3xl font-semibold tracking-tight">{data.meta.title}</h1>
    </header>

    <div class="prose prose-neutral max-w-none dark:prose-invert">
      <Body />
    </div>

    {#if faq.length > 0}
      <section aria-labelledby="post-faq" class="prose prose-neutral mt-10 max-w-none dark:prose-invert">
        <h2 id="post-faq">Questions people ask</h2>
        {#each faq as item (item.question)}
          <h3>{item.question}</h3>
          <p>{item.answer}</p>
        {/each}
      </section>
    {/if}
  </article>
</div>
