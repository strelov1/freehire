<script lang="ts">
  import { ArrowRight } from '@lucide/svelte';
  import { resolve } from '$app/paths';
  import { page } from '$app/state';
  import Seo from '#lib/components/Seo.svelte';
  import {
    courseJsonLd,
    courseLevelLabel,
    courseSourceLabel,
    formatDuration,
    languageLabel,
    priceLabel,
  } from '#lib/courses.js';
  import { skillLabel } from '#lib/facetLabels.js';
  import { CERTIFICATION_LABELS } from '#lib/labels.js';
  import { breadcrumbJsonLd, jsonLdScript, metaDescription } from '#lib/seo.js';
  import { Alert, Badge, Breadcrumbs, Button } from '#lib/ui/index.js';
  import type { PageData } from './$types';

  let { data }: { data: PageData } = $props();

  const course = $derived(data.course);
  const origin = $derived(page.url.origin);
  const canonical = $derived(`${origin}/courses/${course.slug}`);
  const closed = $derived(course.closed_at !== null);
  const source = $derived(courseSourceLabel(course.source));

  const title = $derived(`${course.title} — ${course.provider || source} · freehire`);
  const description = $derived(
    metaDescription(course.summary || `${course.title}, an online course from ${course.provider || source}.`),
  );

  const facts = $derived(
    [
      ['Level', course.level ? courseLevelLabel(course.level) : null],
      ['Duration', formatDuration(course.duration_hours)],
      ['Language', course.language ? languageLabel(course.language) : null],
      ['Price', priceLabel(course.is_free)],
    ].filter(([, value]) => value),
  );

  const jsonLd = $derived(
    jsonLdScript([
      ...(closed ? [] : [courseJsonLd(course)]),
      breadcrumbJsonLd([
        { name: 'Courses', url: `${origin}/courses` },
        { name: course.title, url: canonical },
      ]),
    ]),
  );
</script>

<Seo {title} {description} {canonical} robots={closed ? 'noindex, follow' : undefined} {jsonLd} />

<div class="mx-auto w-full max-w-3xl px-4 py-6">
  <Breadcrumbs items={[{ name: 'Courses', href: '/courses' }, { name: course.title }]} class="mb-4" />

  {#if closed}
    <Alert class="mb-4">{source} no longer lists this course.</Alert>
  {/if}

  <h1 class="text-2xl font-bold tracking-tight" dir="auto">{course.title}</h1>
  {#if course.provider}
    <p class="mt-1 text-sm text-muted-foreground">
      by
      <a class="underline" href="{resolve('/courses')}?{new URLSearchParams({ provider: course.provider })}">
        {course.provider}
      </a>
    </p>
  {/if}

  {#if facts.length}
    <dl class="mt-5 grid gap-3 text-sm sm:grid-cols-4">
      {#each facts as [name, value] (name)}
        <div>
          <dt class="text-muted-foreground">{name}</dt>
          <dd class="font-medium">{value}</dd>
        </div>
      {/each}
    </dl>
  {/if}

  {#if course.summary}
    <p class="mt-5 text-base leading-relaxed" dir="auto">{course.summary}</p>
  {/if}

  {#if course.certifications.length}
    <h2 class="mt-6 text-base font-semibold">Prepares for</h2>
    <div class="mt-2 flex flex-wrap gap-2">
      {#each course.certifications as certification (certification)}
        <a href="{resolve('/courses')}?{new URLSearchParams({ certification })}">
          <Badge variant="outline">
            {data.certificationNames[certification] ?? CERTIFICATION_LABELS[certification] ?? certification}
          </Badge>
        </a>
      {/each}
    </div>
  {/if}

  {#if course.skills.length}
    <h2 class="mt-6 text-base font-semibold">Skills</h2>
    <div class="mt-2 flex flex-wrap gap-2">
      {#each course.skills as skill (skill)}
        <a href="{resolve('/courses')}?{new URLSearchParams({ skill })}">
          <Badge variant="secondary">{skillLabel(skill)}</Badge>
        </a>
      {/each}
    </div>
  {/if}

  <div class="mt-6">
    <!-- nofollow, like a job's apply link: the destination is a third party's page. -->
    <Button variant="cta" size="lg" href={course.url} target="_blank" rel="nofollow noopener noreferrer">
      View on {source}
      <ArrowRight class="size-4" />
    </Button>
  </div>
</div>
