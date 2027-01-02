<script lang="ts">
  import { goto } from '$app/navigation';
  import { resolve } from '$app/paths';
  import { page } from '$app/state';
  import { SvelteURLSearchParams } from 'svelte/reactivity';
  import Pagination from '#lib/components/Pagination.svelte';
  import Seo from '#lib/components/Seo.svelte';
  import {
    CERTIFICATION_CATEGORIES,
    CERTIFICATION_LEVELS,
    certificationFiltersToParams,
    certificationIssuerName,
    certificationJobsLabel,
    certificationMeta,
  } from '#lib/certifications.js';
  import { pageCount } from '#lib/pagination.js';
  import { breadcrumbJsonLd, collectionPageJsonLd, jsonLdScript } from '#lib/seo.js';
  import { Badge, Button, EmptyState, Input } from '#lib/ui/index.js';
  import type { PageData } from './$types';

  let { data }: { data: PageData } = $props();

  const HEADING = 'Certifications employers ask for';
  const DESCRIPTION =
    'Cloud, security, DevOps, project management, finance and safety certifications, ordered by how many open jobs name them.';

  const origin = $derived(page.url.origin);
  const params = $derived(certificationFiltersToParams(data.filters));
  const filtered = $derived(Object.entries(data.filters).some(([key, v]) => key !== 'sort' && v !== ''));
  // A filtered or re-sorted list is a view of the one indexable page, not a page of its own.
  const canonical = $derived(
    `${origin}/certifications${params.size === 0 && data.pageNumber > 1 ? `?page=${data.pageNumber}` : ''}`,
  );
  const title = $derived(
    data.pageNumber > 1
      ? `${HEADING} — page ${data.pageNumber} · freehire`
      : 'Certifications by job demand: cloud, security, PM, finance · freehire',
  );
  const jsonLd = $derived(
    jsonLdScript([
      collectionPageJsonLd(
        HEADING,
        DESCRIPTION,
        canonical,
        data.certifications.map((c) => ({ name: c.name, url: `${origin}/certifications/${c.slug}` })),
      ),
      breadcrumbJsonLd([
        { name: 'freehire', url: `${origin}/` },
        { name: 'Certifications', url: `${origin}/certifications` },
      ]),
    ]),
  );

  // The form is a plain GET, so it works without a script; with one, a changed select
  // applies at once and empty fields stay out of the address.
  function apply(form: HTMLFormElement) {
    const next = new SvelteURLSearchParams();
    for (const [key, value] of new FormData(form)) {
      if (typeof value === 'string' && value !== '' && !(key === 'sort' && value === 'demand')) next.set(key, value);
    }
    // eslint-disable-next-line svelte/no-navigation-without-resolve -- a query on a resolved path
    void goto(`${resolve('/certifications')}${next.size > 0 ? `?${next}` : ''}`, { reset: false });
  }

  const selectClass =
    'rounded-lg border border-input bg-transparent py-2 pl-2 pr-1 text-sm text-foreground focus-visible:border-ring focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring dark:bg-input/30';
</script>

<Seo {title} description={DESCRIPTION} {canonical} robots={params.size > 0 ? 'noindex, follow' : undefined} />

<svelte:head>
  <!-- eslint-disable-next-line svelte/no-at-html-tags -- non-executable JSON-LD built by jsonLdScript, which escapes `<` -->
  {@html jsonLd}
</svelte:head>

<div class="mx-auto w-full max-w-4xl px-4 py-6">
  <h1 class="text-2xl font-bold tracking-tight">{HEADING}</h1>
  <p class="mt-1 text-sm text-muted-foreground">{DESCRIPTION}</p>

  <form
    method="get"
    action={resolve('/certifications')}
    class="mt-5 flex flex-wrap items-center gap-2"
    onsubmit={(e) => {
      e.preventDefault();
      apply(e.currentTarget);
    }}
    onchange={(e) => apply(e.currentTarget)}
  >
    <Input
      type="search"
      name="q"
      value={data.filters.q}
      maxlength={100}
      placeholder="Search certifications…"
      aria-label="Search certifications"
      class="w-full sm:w-64"
    />
    <select
      name="issuer"
      aria-label="Issuer"
      class={selectClass}
      value={certificationIssuerName(data.issuers, data.filters.issuer)}
    >
      <option value="">All issuers</option>
      {#each data.issuers as issuer (issuer.name)}
        <option value={issuer.name}>{issuer.name} ({issuer.certifications})</option>
      {/each}
    </select>
    <select name="category" aria-label="Category" class={selectClass} value={data.filters.category}>
      <option value="">All categories</option>
      {#each CERTIFICATION_CATEGORIES as category (category.value)}
        <option value={category.value}>{category.label}</option>
      {/each}
    </select>
    <select name="level" aria-label="Level" class={selectClass} value={data.filters.level}>
      <option value="">All levels</option>
      {#each CERTIFICATION_LEVELS as level (level.value)}
        <option value={level.value}>{level.label}</option>
      {/each}
    </select>
    <select name="sort" aria-label="Sort certifications" class={selectClass} value={data.filters.sort}>
      <option value="demand">Most jobs first</option>
      <option value="name">Name</option>
    </select>
    <noscript><Button type="submit" size="sm">Apply</Button></noscript>
  </form>

  <p class="mt-4 text-sm text-muted-foreground">
    {data.total.toLocaleString('en-US')}
    {data.total === 1 ? 'certification' : 'certifications'}
  </p>

  {#if data.certifications.length === 0}
    <EmptyState
      title={filtered ? 'No certifications match these filters.' : 'No certifications listed yet.'}
      description={filtered ? 'Try another issuer or category, or clear the search.' : 'Check back tomorrow.'}
    >
      {#snippet action()}
        {#if filtered}<Button href={resolve('/certifications')} size="sm">Clear filters</Button>{/if}
      {/snippet}
    </EmptyState>
  {:else}
    <ul class="mt-2 flex flex-col gap-3">
      {#each data.certifications as certification (certification.slug)}
        <li>
          <a
            href={resolve('/certifications/[slug]', { slug: certification.slug })}
            class="flex flex-col gap-1 rounded-lg border border-border px-4 py-3 transition-colors hover:bg-accent"
          >
            <span class="flex items-start justify-between gap-2">
              <span class="font-medium">{certification.name}</span>
              {#if certification.job_count !== null}
                <Badge variant="secondary" class="shrink-0">{certificationJobsLabel(certification.job_count)}</Badge>
              {/if}
            </span>
            <span class="text-sm text-muted-foreground">{certificationMeta(certification)}</span>
          </a>
        </li>
      {/each}
    </ul>
    <Pagination
      current={data.pageNumber}
      total={pageCount(data.total)}
      pathname={resolve('/certifications')}
      {params}
    />
  {/if}
</div>
