<script lang="ts">
  import { ArrowRight } from '@lucide/svelte';
  import { resolve } from '$app/paths';
  import { page } from '$app/state';
  import Seo from '#lib/components/Seo.svelte';
  import { certificationJobsLabel, certificationJobsQuery, certificationMeta } from '#lib/certifications.js';
  import { courseSourceLabel, formatDuration } from '#lib/courses.js';
  import { skillLabel } from '#lib/facetLabels.js';
  import { locale } from '#lib/i18n/currentLocale.svelte.js';
  import { breadcrumbJsonLd, jsonLdScript, metaDescription } from '#lib/seo.js';
  import { Alert, Badge, Breadcrumbs, Button } from '#lib/ui/index.js';
  import type { PageData } from './$types';

  let { data }: { data: PageData } = $props();

  const certification = $derived(data.certification);
  const courses = $derived(data.courses);
  const origin = $derived(page.url.origin);
  const canonical = $derived(`${origin}/certifications/${certification.slug}`);
  const closed = $derived(certification.closed_at !== null);
  // A withdrawn certification is no longer counted, so its last number is not repeated.
  const jobs = $derived(closed ? null : certificationJobsLabel(certification.job_count));
  const countedOn = $derived(
    certification.job_count_at
      ? new Date(certification.job_count_at).toLocaleDateString(locale(), {
          day: 'numeric',
          month: 'long',
          year: 'numeric',
          timeZone: 'UTC',
        })
      : null,
  );
  const title = $derived(`${certification.name} — ${certification.issuer} certification · freehire`);
  const description = $derived(
    metaDescription(
      [certification.summary, jobs ? `${jobs} mention it on freehire.` : ''].filter(Boolean).join(' ') ||
        `${certification.name}, a certification from ${certification.issuer}.`,
    ),
  );
  const breadcrumbItems = $derived([{ name: 'Certifications', href: '/certifications' }, { name: certification.name }]);
  const jsonLd = $derived(
    jsonLdScript([
      breadcrumbJsonLd(
        breadcrumbItems.map((item) => ({ name: item.name, url: item.href ? `${origin}${item.href}` : canonical })),
      ),
    ]),
  );
</script>

<Seo {title} {description} {canonical} robots={closed ? 'noindex, follow' : undefined} {jsonLd} />

<div class="mx-auto w-full max-w-3xl px-4 py-6">
  <Breadcrumbs items={breadcrumbItems} class="mb-4" />

  {#if closed}
    <Alert class="mb-4">This certification is no longer on its issuer's list. Check the issuer's page.</Alert>
  {/if}

  <h1 class="text-2xl font-bold tracking-tight">{certification.name}</h1>
  <p class="mt-1 text-sm text-muted-foreground">{certificationMeta(certification)}</p>

  {#if certification.summary}
    <p class="mt-5 text-base leading-relaxed">{certification.summary}</p>
  {/if}

  {#if certification.skills.length > 0}
    <ul class="mt-4 flex flex-wrap gap-2" aria-label="Skills">
      {#each certification.skills as skill (skill)}
        <li><Badge variant="secondary">{skillLabel(skill)}</Badge></li>
      {/each}
    </ul>
  {/if}

  {#if jobs && certification.search_phrase}
    <section class="mt-6 rounded-lg border border-border p-4">
      <h2 class="text-base font-semibold">{jobs} mention it</h2>
      <p class="mt-1 text-sm text-muted-foreground">
        Open postings that match “{certification.search_phrase}”{#if countedOn}, counted on {countedOn}{/if}.
      </p>
      {#if certification.job_count}
        <p class="mt-3 text-sm">
          <!-- eslint-disable-next-line svelte/no-navigation-without-resolve -- a query on a resolved path -->
          <a href={`${resolve('/jobs')}?${certificationJobsQuery(certification.search_phrase)}`} class="underline">
            See the jobs
          </a>
        </p>
      {/if}
    </section>
  {/if}

  {#if !closed && courses && courses.items.length > 0}
    <section class="mt-6">
      <h2 class="text-base font-semibold">Courses for this certification</h2>
      <ul class="mt-2 flex flex-col gap-2">
        {#each courses.items as course (course.slug)}
          <li>
            <a
              href={resolve('/courses/[slug]', { slug: course.slug })}
              class="block rounded-lg border border-border px-4 py-2 transition-colors hover:bg-accent"
            >
              <span class="font-medium" dir="auto">{course.title}</span>
              <span class="block text-sm text-muted-foreground" dir="auto">
                {[course.provider, formatDuration(course.duration_hours), `via ${courseSourceLabel(course.source)}`]
                  .filter(Boolean)
                  .join(' · ')}
              </span>
            </a>
          </li>
        {/each}
      </ul>
      {#if courses.total > courses.items.length}
        <p class="mt-2 text-sm">
          <!-- eslint-disable-next-line svelte/no-navigation-without-resolve -- a query on a resolved path -->
          <a
            href="{resolve('/courses')}?{new URLSearchParams({ certification: certification.slug })}"
            class="underline"
          >
            See all {courses.total.toLocaleString(locale())} courses
          </a>
        </p>
      {/if}
    </section>
  {/if}

  <div class="mt-6">
    <!-- The issuer's own page, with no partner code. -->
    <Button variant="cta" size="lg" href={certification.url} target="_blank" rel="nofollow noopener noreferrer">
      Official page
      <ArrowRight class="size-4" />
    </Button>
  </div>
</div>
