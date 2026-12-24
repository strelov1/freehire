<script lang="ts">
  import { resolve } from '$app/paths';
  import { api } from '#lib/api.js';
  import { page } from '$app/state';
  import JobRelated from '#lib/components/JobRelated.svelte';
  import JobSeeAlso from '#lib/components/JobSeeAlso.svelte';
  import JobView from '#lib/components/JobView.svelte';
  import Seo from '#lib/components/Seo.svelte';
  import { filterHref } from '#lib/enrichment.js';
  import { categoryLabel } from '#lib/labels.js';
  import { categoryLandingLink } from '#lib/roleLandings.js';
  import { breadcrumbJsonLd, jobPageRobots, jobPageTitle, jsonLdScript, metaDescription } from '#lib/seo.js';
  import { jobPostingJsonLd } from '#lib/seoJobPosting.js';
  import type { Job } from '#lib/types.js';
  import { Breadcrumbs } from '#lib/ui/index.js';
  import type { PageData } from './$types';

  let { data }: { data: PageData } = $props();

  // Loaded in the browser, not in +page.server.ts: see the note there. A failure (search
  // disabled, no neighbours yet) leaves the list empty rather than breaking the page.
  let similar = $state<Job[]>([]);
  $effect(() => {
    const slug = data.job.public_slug;
    let current = true;
    api
      .getSimilarJobs(slug)
      .then((jobs) => {
        if (current) similar = jobs;
      })
      .catch(() => {});
    return () => {
      current = false;
      similar = [];
    };
  });

  // The view beacon: a person's visit may queue the posting for a liveness re-check. Sent from
  // the browser only (an $effect never runs in SSR), so server renders queue nothing; crawlers
  // that run JavaScript are dropped by the server's user-agent check.
  // Once per posting (keyed on the slug, so a reload of the same job's data does not resend);
  // a failure is ignored and never shows on the page.
  const viewedSlug = $derived(data.job.public_slug);
  $effect(() => {
    api.markJobViewed(viewedSlug).catch(() => {});
  });

  const marketLink = $derived(categoryLandingLink(data.job.enrichment.category));
  const origin = $derived(page.url.origin);
  const canonical = $derived(`${origin}/jobs/${data.job.public_slug}`);
  // The per-job OG preview lives beside the canonical URL; og:image must be absolute.
  const ogImage = $derived(`${canonical}/og.png`);
  // A blank job body strips to "", which would otherwise suppress the
  // <meta name="description"> tag entirely (Seo.svelte omits it when empty).
  const description = $derived(
    metaDescription(data.job.description) ||
      (data.job.company
        ? `${data.job.title} at ${data.job.company} — apply on freehire.`
        : `${data.job.title} — apply on freehire.`),
  );
  // The one breadcrumb trail behind both the visible nav (via visibleBreadcrumbItems below)
  // and the structured data — a single array so the two can never disagree about what the
  // trail is. There used to
  // be no `Jobs` level here: `/jobs` was a 301 to `/`, and a trail step naming a redirect
  // is a step Google resolves away. That is now backwards — `/jobs` is the real feed and
  // `/` is the one that redirects (jobs/+page.server.ts's own comment: "The feed used to
  // live at `/`, which is now the landing page") — so the level belongs back.
  //
  // The category level in between is the same facet `/jobs` itself filters on
  // (search.query_filter's StringFacets["category"]), via filterHref — the same helper
  // every other facet link in the app builds its /jobs?<facet>= URL through, rather than
  // a hand-rolled, unencoded string. `categoryLabel` matches what marketLink.label would
  // say when marketLink exists (categoryLandingLink sets it from the same function) and
  // also covers a category the market-landing table doesn't publish (marketLink null,
  // e.g. `other`); a job with no category at all skips the level.
  const breadcrumbItems = $derived([
    { name: 'Jobs', href: '/jobs' },
    ...(data.job.enrichment.category
      ? [
          {
            name: categoryLabel(data.job.enrichment.category),
            href: filterHref('category', data.job.enrichment.category),
          },
        ]
      : []),
    { name: data.job.title },
  ]);
  // Drops the trailing current-page entry for the visible nav: JobView renders the same
  // title as the <h1> right below it, so repeating it here only wraps a long title onto
  // a second line. JSON-LD below keeps the full breadcrumbItems — schema.org's
  // BreadcrumbList is meant to name the page itself.
  const visibleBreadcrumbItems = $derived(breadcrumbItems.slice(0, -1));
  const jsonLd = $derived(
    jsonLdScript([
      jobPostingJsonLd(data.job, origin),
      breadcrumbJsonLd(
        breadcrumbItems.map((item) => ({
          name: item.name,
          url: item.href ? `${origin}${item.href}` : canonical,
        })),
      ),
    ]),
  );
</script>

<!-- A closed posting, and a talent network's, stays readable but drops out of search results. -->
<Seo title={jobPageTitle(data.job)} {description} {canonical} image={ogImage} robots={jobPageRobots(data.job)} />

<svelte:head>
  <!-- JobPosting structured data — eligible for Google Jobs. -->
  <!-- eslint-disable-next-line svelte/no-at-html-tags -- non-executable JSON-LD built by jsonLdScript, which escapes `<`; raw injection is the only way to emit a structured-data <script> -->
  {@html jsonLd}
</svelte:head>

<!-- Slightly wider mobile gutter than the site-wide px-4: the description is dense
     raw text with no card wrapper, so 16px reads tight against the edge; sm+ falls
     back to the shared px-4 rhythm. -->
<div class="mx-auto w-full max-w-6xl px-5 py-6 sm:px-4">
  <JobView job={data.job} applyForm={data.applyForm} hasSimilar={similar.length > 0} />

  <!-- `#similar-jobs` is where a closed posting's notice points its reader. JobRelated opens
       on the Similar tab whenever there are similar postings, which is the only case in
       which JobView offers the link. Full page width: the rail above has ended by here. -->
  <div id="similar-jobs">
    <JobRelated
      {similar}
      copies={data.copies}
      copiesTotal={data.copiesTotal}
      copiesTotalCapped={data.copiesTotalCapped}
      slug={data.job.public_slug}
    />
  </div>

  <!-- Below the related postings and right above "See also" on every width: at the top
       of the page it sat far from the title/apply button on a phone, and it stole space
       from the match card and provenance line above the title on a wide screen too. -->
  <Breadcrumbs items={visibleBreadcrumbItems} class="my-4" />

  <JobSeeAlso cards={data.seeAlso} />

  <!-- The bridge from a posting to the market pages. Costs nothing to render: the
       category is already on the job, and the category table needs no gate check
       (see categoryLandingLink). Without this the /roles tree is reachable only from
       the footer and the sitemap, which is how a page ends up crawled but not
       weighted. -->
  {#if marketLink}
    <p class="mt-8 text-sm">
      <a
        href={resolve('/roles/[category]', { category: marketLink.slug })}
        class="text-foreground underline decoration-border underline-offset-4 hover:decoration-foreground"
      >
        {marketLink.label} jobs by country — openings, pay and top skills →
      </a>
    </p>
  {/if}
</div>
