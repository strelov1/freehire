<script lang="ts">
  import { onMount, untrack } from 'svelte';
  import { CalendarX } from '@lucide/svelte';
  import { goto } from '$app/navigation';
  import { resolve } from '$app/paths';
  import { navigating, page } from '$app/state';
  import type { TechEvent } from '#lib/api.js';
  import { EVENT_FACETS, EventFilterStore } from '#lib/eventFilters.svelte.js';
  import { setListSearchTarget } from '#lib/listSearch.svelte.js';
  import { pageCount } from '#lib/pagination.js';
  import { breadcrumbJsonLd, collectionPageJsonLd, jsonLdScript } from '#lib/seo.js';
  import {
    eventFiltersFromParams,
    eventListHref,
    eventListSeo,
    type EventFilters,
    type EventLanding,
    type EventSort,
  } from '#lib/techEvents.js';
  import { syncOnNavigation } from '#lib/urlSynced.svelte.js';
  import { toSearchString } from '#lib/urlSearchString.js';
  import { Button, EmptyState } from '#lib/ui/index.js';
  import EventCard from './EventCard.svelte';
  import EventFilterModal from './filters/EventFilterModal.svelte';
  import FacetFilterSummary from './filters/FacetFilterSummary.svelte';
  import ListToolbar from './ListToolbar.svelte';
  import Pagination from './Pagination.svelte';
  import Seo from './Seo.svelte';

  // The whole event list page — SEO head, heading, filters, cards, paging — shared by
  // /events and each kind landing under it, which differ only in `landing`. The rows
  // come from the route's `load` (`loadEventList`), so every card and page link is in
  // the server-rendered HTML.
  //
  // The filters are the shared filter stack the company catalog uses: the sidebar
  // summary, the All-filters modal and the header search, over a URL-synced store.
  // Where the catalog then fetches on the client, this page re-runs its `load`: a
  // settled filter change navigates to the new address.
  let {
    data,
    landing,
  }: {
    data: { events: TechEvent[]; total: number; filters: EventFilters; pageNumber: number };
    landing?: EventLanding;
  } = $props();

  const DEFAULT_TITLE = 'Tech events: hackathons, conferences, CTFs and contests · freehire';
  const DEFAULT_DESCRIPTION =
    'Upcoming hackathons, tech conferences, CTF competitions and programming contests, with dates, prizes and registration deadlines — gathered from public event platforms.';

  // A landing is fixed for the component's life: each one is its own route.
  // svelte-ignore state_referenced_locally
  const landingKind = landing?.kind;
  const filters = new EventFilterStore(new URLSearchParams(page.url.search), landingKind);
  let modalOpen = $state(false);

  const path = $derived(landing?.path ?? '/events');
  const origin = $derived(page.url.origin);
  const seo = $derived(
    eventListSeo(origin, path, data.filters, data.pageNumber, { landing: !!landing, total: data.total }),
  );
  const description = $derived(landing?.description ?? DEFAULT_DESCRIPTION);
  const heading = $derived(landing?.heading ?? 'Upcoming tech events');
  const title = $derived.by(() => {
    const base = landing?.title ?? DEFAULT_TITLE;
    return data.pageNumber > 1 ? base.replace(' · freehire', ` — page ${data.pageNumber} · freehire`) : base;
  });
  const filtered = $derived(filters.params.size > 0);
  // Where the loaded list lives — page links go there, so a query-form /events?kind=ctf
  // pages on as /events/ctf instead of dropping the kind.
  const listTarget = $derived(eventListHref(filters.applied));

  const jsonLd = $derived(
    jsonLdScript([
      collectionPageJsonLd(
        heading,
        description,
        seo.canonical,
        data.events.map((e) => ({ name: e.title, url: `${origin}/events/${e.slug}` })),
      ),
      breadcrumbJsonLd([
        { name: 'freehire', url: `${origin}/` },
        { name: 'Events', url: `${origin}/events` },
        ...(landing ? [{ name: landing.heading, url: `${origin}${landing.path}` }] : []),
      ]),
    ]),
  );

  // The header search box and its All-filters trigger drive this page's store.
  onMount(() => {
    setListSearchTarget({
      get value() {
        return filters.value;
      },
      commitQuery: (q) => filters.commitQuery(q),
      openFilters: () => (modalOpen = true),
      activeFilters: () => filters.active,
    });
    return () => {
      setListSearchTarget(null);
      filters.dispose();
    };
  });

  // A settled filter change (the store has already rewritten the query shallowly)
  // becomes a real navigation, so `load` lists the new set — from page 1, since the
  // store's params carry no page. A change of kind can change the path too: one landing
  // kind is its landing, anything else is /events. Back/forward and page links arrive
  // with the address already matching, and pass — unless a navigation to another list
  // is still loading (select, then clear before it lands): that one is superseded, or
  // it would land and bring the cleared filter back.
  $effect(() => {
    const next = href(filters.applied);
    untrack(() => {
      const here = eventFiltersFromParams(new URLSearchParams(page.url.search));
      const pending = navigating.to?.url;
      const settled = !pending || `${pending.pathname}${pending.search}` === next;
      if (settled && next === href(landingKind ? { ...here, kind: [landingKind] } : here)) return;
      // eslint-disable-next-line svelte/no-navigation-without-resolve -- the store's query appended to a resolved list path
      void goto(next, { replace: true, reset: false });
    });
  });
  const href = (f: EventFilters) => {
    const target = eventListHref(f);
    const qs = toSearchString(target.params);
    return `${resolve(target.path)}${qs ? `?${qs}` : ''}`;
  };

  syncOnNavigation(filters);
</script>

{#snippet sortSelect()}
  <label class="flex shrink-0 items-center gap-1.5 text-sm text-muted-foreground">
    <span class="hidden sm:inline">Sort</span>
    <select
      aria-label="Sort events"
      class="rounded-lg border border-input bg-transparent py-2 pl-2 pr-1 text-sm text-foreground transition-colors focus-visible:border-ring focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring md:py-1 dark:bg-input/30"
      value={filters.value.sort}
      onchange={(e) => filters.setSort(e.currentTarget.value as EventSort)}
    >
      <option value="start">Starting soonest</option>
      <option value="deadline">Deadline soonest</option>
    </select>
  </label>
{/snippet}

<Seo {title} {description} canonical={seo.canonical} robots={seo.robots} />

<svelte:head>
  <!-- eslint-disable-next-line svelte/no-at-html-tags -- non-executable JSON-LD built by jsonLdScript, which escapes `<`; raw injection is the only way to emit a structured-data <script> -->
  {@html jsonLd}
</svelte:head>

<div class="mx-auto w-full max-w-6xl px-4 py-6">
  <h1 class="text-2xl font-bold tracking-tight">{heading}</h1>
  <p class="mt-1 text-sm text-muted-foreground">{description}</p>

  <!-- The sidebar and toolbar of the company catalog (CompaniesView), over this page's
       store. On a phone the header's All-filters trigger opens the modal instead. -->
  <div class="mt-6 flex gap-6">
    <aside class="hidden w-72 shrink-0 md:block">
      <div
        class="sticky top-header-air max-h-[calc(100vh-6.5rem)] overflow-y-auto rounded-xl border border-border bg-card p-4"
      >
        <FacetFilterSummary facets={EVENT_FACETS} store={filters} onOpen={() => (modalOpen = true)} />
      </div>
    </aside>

    <div class="min-w-0 flex-1">
      <ListToolbar total={data.total} unit={data.total === 1 ? 'event' : 'events'} controls={sortSelect} />

      {#if data.events.length === 0}
        <EmptyState
          title={filtered ? 'No events match these filters.' : 'No upcoming events right now.'}
          description={
            filtered
              ? 'Try another format or country, or clear the search.'
              : 'New events are added several times a day.'
          }
        >
          {#snippet icon()}<CalendarX class="size-6" aria-hidden="true" />{/snippet}
          {#snippet action()}
            {#if filtered}<Button onclick={() => filters.clear()} size="sm">Clear filters</Button>{/if}
          {/snippet}
        </EmptyState>
      {:else}
        <div class="flex flex-col gap-3">
          {#each data.events as event (event.slug)}
            <EventCard {event} />
          {/each}
        </div>
        <Pagination
          current={data.pageNumber}
          total={pageCount(data.total)}
          pathname={resolve(listTarget.path)}
          params={listTarget.params}
        />
      {/if}
    </div>
  </div>
</div>

<EventFilterModal store={filters} open={modalOpen} onClose={() => (modalOpen = false)} />
