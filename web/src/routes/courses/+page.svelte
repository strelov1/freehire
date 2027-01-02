<script lang="ts">
  import { onMount } from 'svelte';
  import { BookOpen, X } from '@lucide/svelte';
  import { goto } from '$app/navigation';
  import { resolve } from '$app/paths';
  import { navigating, page } from '$app/state';
  import ListToolbar from '#lib/components/ListToolbar.svelte';
  import Pagination from '#lib/components/Pagination.svelte';
  import Seo from '#lib/components/Seo.svelte';
  import {
    COURSE_LANGUAGES,
    COURSE_LEVELS,
    COURSE_SOURCES,
    courseFiltersFromParams,
    courseFiltersToParams,
    courseLevelLabel,
    courseListSeo,
    type CourseFilters,
    courseSourceLabel,
    formatDuration,
    type CourseFacet,
    languageLabel,
    priceLabel,
  } from '#lib/courses.js';
  import { skillLabel } from '#lib/facetLabels.js';
  import { CERTIFICATION_LABELS } from '#lib/labels.js';
  import { setListSearchTarget } from '#lib/listSearch.svelte.js';
  import { pageCount } from '#lib/pagination.js';
  import { breadcrumbJsonLd, collectionPageJsonLd, jsonLdScript } from '#lib/seo.js';
  import { toSearchString } from '#lib/urlSearchString.js';
  import { Badge, Button, EmptyState } from '#lib/ui/index.js';
  import type { PageData } from './$types';

  // The course list. Every view is its own address: the words come from the header's
  // search box, each select navigates and the other facets are plain links.
  let { data }: { data: PageData } = $props();

  const heading = 'Online courses';
  const description =
    'Online courses and learning paths from Coursera, MIT and Microsoft Learn, searchable by skill, level and language.';

  const filters = $derived(data.filters);
  const params = $derived(courseFiltersToParams(filters));
  const origin = $derived(page.url.origin);
  const seo = $derived(courseListSeo(origin, filters, data.pageNumber, data.total));
  const title = $derived(
    data.pageNumber > 1
      ? `Online courses — page ${data.pageNumber} · freehire`
      : 'Online courses and learning paths · freehire',
  );
  const jsonLd = $derived(
    jsonLdScript([
      collectionPageJsonLd(
        heading,
        description,
        seo.canonical,
        data.courses.map((c) => ({ name: c.title, url: `${origin}/courses/${c.slug}` })),
      ),
      breadcrumbJsonLd([
        { name: 'freehire', url: `${origin}/` },
        { name: 'Courses', url: `${origin}/courses` },
      ]),
    ]),
  );

  const selects = $derived([
    { name: 'source', label: 'All sources', options: Object.entries(COURSE_SOURCES) },
    { name: 'level', label: 'Any level', options: Object.entries(COURSE_LEVELS) },
    {
      name: 'language',
      label: 'Any language',
      // A code only the URL names is listed too, so its filter shows and can be dropped.
      options: [...new Set<string>([...COURSE_LANGUAGES, ...filters.language])].map((code) => [
        code,
        languageLabel(code),
      ]),
    },
  ] as const);

  const href = (f: CourseFilters) => {
    const next = courseFiltersToParams(f);
    return `${resolve('/courses')}${next.size ? `?${toSearchString(next)}` : ''}`;
  };

  // What the visitor has asked for so far: the list still loading, else the one shown. A
  // choice made on top of it then keeps the one before. Read from the address, never from
  // `data`: on the way to another page `data` is already that page's while this one still
  // stands, and the header would read a list that is not there.
  const applied = () => {
    const pending = navigating.to?.url;
    return courseFiltersFromParams((pending?.pathname === page.url.pathname ? pending : page.url).searchParams);
  };
  const apply = (change: Partial<CourseFilters>) =>
    // eslint-disable-next-line svelte/no-navigation-without-resolve -- the filters appended to a resolved path
    void goto(href({ ...applied(), ...change }), { reset: false });
  const choose = (facet: CourseFacet, value: string) => apply({ [facet]: value ? [value] : [] });

  // The header search box searches this list.
  onMount(() => {
    setListSearchTarget({
      get value() {
        return applied();
      },
      commitQuery: (q) => apply({ q: q.trim() }),
    });
    return () => setListSearchTarget(null);
  });

  // The facets set by a link rather than a control, and every value of a select's facet past
  // the one it shows (a hand-written address), each removable. A chip's link starts from
  // what has been asked for, so one clicked while a choice is still loading keeps it.
  const chips = $derived(
    [
      ...filters.source.slice(1).map((value) => ({ key: 'source' as const, value, label: courseSourceLabel(value) })),
      ...filters.level.slice(1).map((value) => ({ key: 'level' as const, value, label: courseLevelLabel(value) })),
      ...filters.language.slice(1).map((value) => ({ key: 'language' as const, value, label: languageLabel(value) })),
      ...filters.provider.map((value) => ({ key: 'provider' as const, value, label: value })),
      ...filters.skill.map((value) => ({ key: 'skill' as const, value, label: skillLabel(value) })),
      ...filters.certification.map((value) => ({
        key: 'certification' as const,
        value,
        label: data.certificationNames?.[value] ?? CERTIFICATION_LABELS[value] ?? value,
      })),
    ].map((chip) => {
      const asked = applied();
      return { ...chip, href: href({ ...asked, [chip.key]: asked[chip.key].filter((v) => v !== chip.value) }) };
    }),
  );
</script>

<Seo {title} {description} canonical={seo.canonical} robots={seo.robots} />

<svelte:head>
  <!-- eslint-disable-next-line svelte/no-at-html-tags -- non-executable JSON-LD built by jsonLdScript, which escapes `<`; raw injection is the only way to emit a structured-data <script> -->
  {@html jsonLd}
</svelte:head>

<div class="mx-auto w-full max-w-3xl px-4 py-6">
  <h1 class="text-2xl font-bold tracking-tight">{heading}</h1>
  <p class="mt-1 text-sm text-muted-foreground">{description}</p>

  <div class="mt-5 flex flex-wrap gap-2">
    {#each selects as select (select.name)}
      <select
        aria-label={select.label}
        aria-describedby={select.name === 'level' ? 'course-level-note' : undefined}
        value={filters[select.name][0] ?? ''}
        onchange={(e) => choose(select.name, e.currentTarget.value)}
        class="rounded-lg border border-input bg-transparent px-2 py-1 text-sm text-foreground focus-visible:border-ring focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring dark:bg-input/30"
      >
        <option value="">{select.label}</option>
        {#each select.options as [value, label] (value)}
          <option {value}>{label}</option>
        {/each}
      </select>
    {/each}
  </div>
  <p id="course-level-note" class="mt-1.5 text-xs text-muted-foreground">
    Only Microsoft Learn states a level, so a level filter hides Coursera and MIT courses.
  </p>

  {#if chips.length}
    <div class="mt-3 flex flex-wrap gap-2">
      {#each chips as chip (chip.key + chip.value)}
        <!-- eslint-disable-next-line svelte/no-navigation-without-resolve -- resolved above, with the query appended -->
        <a href={chip.href} aria-label="Remove filter {chip.label}">
          <Badge variant="secondary">{chip.label} <X class="size-3" aria-hidden="true" /></Badge>
        </a>
      {/each}
    </div>
  {/if}

  <div class="mt-5">
    <ListToolbar total={data.total} unit={data.total === 1 ? 'course' : 'courses'} />

    {#if data.courses.length === 0}
      <EmptyState title="No courses match these filters." description="Try fewer filters or other words.">
        {#snippet icon()}<BookOpen class="size-6" aria-hidden="true" />{/snippet}
        {#snippet action()}<Button href={resolve('/courses')} size="sm">Clear filters</Button>{/snippet}
      </EmptyState>
    {:else}
      <div class="flex flex-col gap-3">
        {#each data.courses as course (course.slug)}
          <a
            href={resolve('/courses/[slug]', { slug: course.slug })}
            class="flex flex-col gap-1.5 rounded-lg border border-border px-4 py-3 transition-colors hover:bg-accent"
          >
            <span class="font-medium" dir="auto">{course.title}</span>
            <p class="text-sm text-muted-foreground" dir="auto">
              {[
                course.provider,
                course.level && courseLevelLabel(course.level),
                formatDuration(course.duration_hours),
                course.language && languageLabel(course.language),
              ]
                .filter(Boolean)
                .join(' · ')}
            </p>
            <div class="flex flex-wrap items-center gap-1.5 text-xs text-muted-foreground">
              {#if priceLabel(course.is_free)}<Badge variant="outline">{priceLabel(course.is_free)}</Badge>{/if}
              {#each course.skills.slice(0, 4) as skill (skill)}
                <Badge variant="secondary">{skillLabel(skill)}</Badge>
              {/each}
              <span class="ml-auto">via {courseSourceLabel(course.source)}</span>
            </div>
          </a>
        {/each}
      </div>
      <Pagination current={data.pageNumber} total={pageCount(data.total)} pathname={resolve('/courses')} {params} />
    {/if}
  </div>
</div>
