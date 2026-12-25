<script lang="ts">
  // The job map: every metro's open postings as one circle, clustered as you zoom out.
  // Full-screen fixed overlay with its own chrome, like the swipe deck.
  //
  // Data: the `metros` facet distribution for the current query (GET /jobs/facets, cached
  // server-side for five minutes) joined with generated metro points. A click on a metro
  // lists its jobs from the ordinary search. Basemap: OpenFreeMap vector tiles. MapLibre is
  // loaded only here, with its CSP build's worker served same-origin (script-src 'self').
  import { onDestroy, onMount } from 'svelte';
  import { page } from '$app/state';
  import { replaceState } from '$app/navigation';
  import { fly } from 'svelte/transition';
  import { prefersReducedMotion } from 'svelte/motion';
  import { ArrowUpRight, Search, X } from '@lucide/svelte';
  import type {
    ExpressionSpecification,
    GeoJSONSource,
    Map as MlMap,
    MapGeoJSONFeature,
    MapMouseEvent,
  } from 'maplibre-gl';
  import { api } from '#lib/api.js';
  import type { Job } from '#lib/types.js';
  import { companyLogoUrl } from '#lib/logo.js';
  import { timeAgo } from '#lib/utils.js';
  import { locale } from '#lib/i18n/currentLocale.svelte.js';
  import { Button, EntityLogo } from '#lib/ui/index.js';
  import {
    metroFeatures,
    metroName,
    metroSearchParams,
    paramsWithView,
    queryParams,
    siteOrigin,
    viewFromParams,
    type MetroPoints,
  } from '#lib/jobMap.js';

  const LIST_LIMIT = 20;
  const STYLE = {
    light: 'https://tiles.openfreemap.org/styles/positron',
    dark: 'https://tiles.openfreemap.org/styles/dark',
  };

  let container: HTMLDivElement;
  let map: MlMap | undefined;
  let points: MetroPoints = {};

  const initialQuery = page.url.searchParams.get('q') ?? '';
  let query = $state(initialQuery);
  let applied = $state(initialQuery);
  let total = $state<number | null>(null);
  let placed = $state(0);
  let failed = $state(false);
  let mapFailed = $state(false);

  let selected = $state<string | null>(page.url.searchParams.get('metro'));
  let jobs = $state<Job[]>([]);
  let metroTotal = $state(0);
  let listLoading = $state(false);
  let listFailed = $state(false);

  const site = $derived(siteOrigin(page.url.origin));
  const allJobsHref = $derived(selected ? `${site}/jobs?${metroSearchParams(applied, selected)}` : `${site}/jobs`);

  let countsToken = 0;
  async function loadCounts() {
    const token = ++countsToken;
    try {
      const res = await api.facetCounts(queryParams(applied), { facets: ['metros'] });
      if (token !== countsToken) return;
      const joined = metroFeatures(res.facets.metros ?? {}, points);
      total = res.total;
      placed = joined.placed;
      failed = false;
      (map?.getSource('metros') as GeoJSONSource | undefined)?.setData(joined.collection);
    } catch {
      if (token === countsToken) failed = true;
    }
  }

  let listToken = 0;
  async function loadJobs(metro: string) {
    const token = ++listToken;
    // Drop the previous list at once: its rows and count belong to another metro or query.
    jobs = [];
    metroTotal = 0;
    listFailed = false;
    listLoading = true;
    try {
      const res = await api.searchJobs(metroSearchParams(applied, metro), LIST_LIMIT, 0);
      if (token !== listToken) return;
      jobs = res.items;
      metroTotal = res.total ?? res.items.length;
    } catch {
      if (token === listToken) listFailed = true;
    } finally {
      if (token === listToken) listLoading = false;
    }
  }

  function syncUrl() {
    if (!map) return;
    const c = map.getCenter();
    const params = paramsWithView(queryParams(applied), { lng: c.lng, lat: c.lat, zoom: map.getZoom() });
    if (selected) params.set('metro', selected);
    // eslint-disable-next-line svelte/no-navigation-without-resolve -- same route, only its query changes
    replaceState(`${page.url.pathname}?${params}`, {});
  }

  function select(metro: string | null) {
    selected = metro;
    if (metro) loadJobs(metro);
    else jobs = [];
    syncUrl();
  }

  // Applies the typed query: recount the map and refresh the open metro's list.
  function applyQuery(next: string) {
    applied = next;
    loadCounts();
    if (selected) loadJobs(selected);
    syncUrl();
  }

  function submit(e: SubmitEvent) {
    e.preventDefault();
    applyQuery(query);
  }

  function clearQuery() {
    query = '';
    if (applied) applyQuery('');
  }

  // A design token as a hex colour MapLibre can parse: the tokens are partly OKLCH,
  // which MapLibre cannot read, so the browser paints one pixel and reports its sRGB.
  function tokenColor(name: string): string {
    const value = getComputedStyle(document.documentElement).getPropertyValue(name).trim();
    const ctx = document.createElement('canvas').getContext('2d', { willReadFrequently: true });
    if (!ctx) return value;
    ctx.fillStyle = value;
    ctx.fillRect(0, 0, 1, 1);
    const [r, g, b] = ctx.getImageData(0, 0, 1, 1).data;
    return '#' + [r, g, b].map((n = 0) => n.toString(16).padStart(2, '0')).join('');
  }

  onMount(() => {
    let cancelled = false;
    (async () => {
      const [{ default: maplibregl }, { default: workerUrl }, data] = await Promise.all([
        import('maplibre-gl'),
        import('maplibre-gl/dist/maplibre-gl-csp-worker.js?url'),
        import('#lib/data/metroPoints.json'),
        import('maplibre-gl/dist/maplibre-gl.css'),
      ]);
      if (cancelled) return;
      points = data.default as unknown as MetroPoints;
      maplibregl.setWorkerUrl(workerUrl);

      const dark = document.documentElement.classList.contains('dark');
      const view = viewFromParams(new URLSearchParams(page.url.search));
      const fill = tokenColor('--chart-1');
      const ink = tokenColor('--foreground');
      const halo = tokenColor('--background');

      map = new maplibregl.Map({
        container,
        style: dark ? STYLE.dark : STYLE.light,
        center: [view.lng, view.lat],
        zoom: view.zoom,
        // The URL keeps zoom 0–22 (viewFromParams); MapLibre would go down to -2.
        minZoom: 0,
        attributionControl: { compact: true },
        dragRotate: false,
        pitchWithRotate: false,
      });
      map.touchZoomRotate.disableRotation();
      // A failed style request never reaches the setup catch: MapLibre reports it here, and
      // without a style 'load' never fires. Later errors (one missing tile) are not fatal.
      map.on('error', () => {
        if (map && !map.isStyleLoaded()) mapFailed = true;
      });
      map.addControl(new maplibregl.NavigationControl({ showCompass: false }), 'bottom-right');

      map.on('load', () => {
        if (!map) return;
        map.addSource('metros', {
          type: 'geojson',
          data: { type: 'FeatureCollection', features: [] },
          cluster: true,
          clusterRadius: 40,
          clusterMaxZoom: 7,
          clusterProperties: { count: ['+', ['get', 'count']] },
        });
        const count: ExpressionSpecification = ['get', 'count'];
        map.addLayer({
          id: 'metro-circles',
          type: 'circle',
          source: 'metros',
          paint: {
            'circle-color': fill,
            'circle-opacity': 0.75,
            // A hairline in the page colour keeps neighbouring circles apart where they crowd.
            'circle-stroke-color': halo,
            'circle-stroke-width': 1,
            // Area grows with the job count: radius by its square root, clamped.
            'circle-radius': ['interpolate', ['linear'], ['sqrt', count], 1, 5, 30, 14, 300, 34, 1500, 60],
          },
        });
        map.addLayer({
          id: 'metro-selected',
          type: 'circle',
          source: 'metros',
          filter: ['==', ['get', 'metro'], selected ?? ''],
          paint: {
            // The open metro: filled solid and ringed in ink, so it reads apart from its neighbours.
            'circle-color': fill,
            'circle-opacity': 1,
            'circle-stroke-color': ink,
            'circle-stroke-width': 3,
            'circle-radius': ['interpolate', ['linear'], ['sqrt', count], 1, 6, 30, 15, 300, 35, 1500, 61],
          },
        });
        map.addLayer({
          id: 'metro-labels',
          type: 'symbol',
          source: 'metros',
          layout: {
            'text-field': [
              'case',
              ['>=', count, 1_000_000],
              ['concat', ['to-string', ['/', ['round', ['/', count, 100_000]], 10]], 'M'],
              ['>=', count, 10_000],
              ['concat', ['to-string', ['round', ['/', count, 1000]]], 'k'],
              ['>=', count, 1000],
              ['concat', ['to-string', ['/', ['round', ['/', count, 100]], 10]], 'k'],
              ['to-string', count],
            ],
            'text-font': ['Noto Sans Bold'],
            'text-size': 12,
            'text-allow-overlap': false,
          },
          paint: { 'text-color': ink, 'text-halo-color': halo, 'text-halo-width': 1.5 },
        });
        loadCounts();
        if (selected) loadJobs(selected);
      });

      map.on('click', 'metro-circles', async (e: MapMouseEvent & { features?: MapGeoJSONFeature[] }) => {
        if (!map) return;
        const f = e.features?.[0];
        if (!f || f.geometry.type !== 'Point') return;
        const props = f.properties ?? {};
        if (props.cluster) {
          const source = map.getSource('metros') as GeoJSONSource;
          const zoom = await source.getClusterExpansionZoom(props.cluster_id as number);
          map.easeTo({ center: f.geometry.coordinates as [number, number], zoom });
          return;
        }
        select(props.metro as string);
      });
      map.on('mouseenter', 'metro-circles', () => map && (map.getCanvas().style.cursor = 'pointer'));
      map.on('mouseleave', 'metro-circles', () => map && (map.getCanvas().style.cursor = ''));
      map.on('moveend', syncUrl);
    })().catch(() => {
      failed = true;
    });
    return () => {
      cancelled = true;
    };
  });

  $effect(() => {
    const metro = selected;
    if (map?.getLayer('metro-selected')) map.setFilter('metro-selected', ['==', ['get', 'metro'], metro ?? '']);
  });

  onDestroy(() => map?.remove());

  function onKeydown(e: KeyboardEvent) {
    if (e.key === 'Escape' && selected) select(null);
  }

  const panelIn = $derived({ y: 16, duration: prefersReducedMotion.current ? 0 : 250 });
</script>

<svelte:window onkeydown={onKeydown} />

<!-- eslint-disable svelte/no-navigation-without-resolve -- links leave the map host for the
     main site's absolute origin (siteOrigin), which resolve() cannot build. -->
<div class="job-map fixed inset-0 z-40 bg-background" class:panel-open={selected !== null}>
  <!-- maplibre-gl.css makes its container position:relative, so the container fills a
       positioned wrapper rather than carrying inset-0 itself. -->
  <div class="absolute inset-0">
    <div bind:this={container} class="h-full w-full" role="region" aria-label="Map of open jobs by city"></div>
  </div>

  <!-- The floating chrome: one search pill and its count, over the map in the glass material. -->
  <div class="pointer-events-none absolute inset-x-0 top-0 flex flex-col items-start gap-2 p-3 pt-safe sm:max-w-md">
    <div
      class="glass pointer-events-auto flex h-12 w-full items-center rounded-full border border-border pr-1 pl-4 shadow-lg focus-within:ring-2 focus-within:ring-ring"
    >
      <a
        href={site + '/'}
        class="shrink-0 rounded-md py-3 text-sm font-bold text-foreground focus-visible:outline-none focus-visible:underline"
        aria-label="freehire home"
      >
        freehire
      </a>
      <span class="mx-3 h-5 w-px shrink-0 bg-border" aria-hidden="true"></span>
      <form class="flex h-full min-w-0 flex-1 items-center gap-2" role="search" onsubmit={submit}>
        <Search class="size-4 shrink-0 text-muted-foreground" aria-hidden="true" />
        <label class="sr-only" for="job-map-q">Search jobs on the map</label>
        <input
          id="job-map-q"
          type="search"
          enterkeyhint="search"
          bind:value={query}
          placeholder="Role, skill or company"
          autocomplete="off"
          class="h-full min-w-0 flex-1 appearance-none bg-transparent text-foreground outline-none placeholder:text-muted-foreground [&::-webkit-search-cancel-button]:appearance-none"
        />
        {#if query}
          <Button
            variant="ghost"
            size="icon"
            class="size-10 shrink-0 rounded-full text-muted-foreground sm:size-8"
            aria-label="Clear search"
            onclick={clearQuery}
          >
            <X class="size-4" />
          </Button>
        {/if}
      </form>
    </div>
    <p
      class="glass pointer-events-auto rounded-full border border-border px-3 py-1 text-xs text-muted-foreground tabular-nums shadow-sm"
      aria-live="polite"
    >
      {#if mapFailed}
        The map could not load.
        <Button variant="ghost" size="sm" class="h-auto p-0 text-xs underline" onclick={() => location.reload()}>
          Reload
        </Button>
      {:else if failed}
        The map could not load jobs. Try again in a moment.
      {:else if total === null}
        Loading jobs…
      {:else}
        <span class="font-medium text-foreground">{placed.toLocaleString(locale())}</span> jobs on the map ·
        {total.toLocaleString(locale())} open in total
      {/if}
    </p>
  </div>

  {#if selected}
    <aside
      transition:fly={panelIn}
      class="glass absolute inset-x-0 bottom-0 flex h-1/2 flex-col overflow-hidden rounded-t-2xl border-t border-border shadow-xl pb-safe sm:inset-x-auto sm:top-3 sm:right-3 sm:bottom-3 sm:h-auto sm:w-96 sm:rounded-2xl sm:border"
      aria-label="Jobs in {metroName(selected)}"
    >
      <header class="flex items-start justify-between gap-3 border-b border-border px-4 pt-4 pb-3">
        <div class="min-w-0">
          <h2 class="truncate text-lg font-semibold text-foreground">{metroName(selected)} area</h2>
          <p class="text-sm text-muted-foreground tabular-nums">
            {listLoading
              ? 'Loading jobs…'
              : `${metroTotal.toLocaleString(locale())} open jobs${applied ? ` for “${applied}”` : ''}`}
          </p>
        </div>
        <Button
          variant="ghost"
          size="icon"
          class="-mt-1 -mr-1 size-11 shrink-0 rounded-full bg-muted text-muted-foreground sm:size-8"
          aria-label="Close"
          onclick={() => select(null)}
        >
          <X class="size-4" />
        </Button>
      </header>
      <ul class="min-h-0 flex-1 divide-y divide-border overflow-y-auto overscroll-contain" aria-busy={listLoading}>
        {#if listLoading && jobs.length === 0}
          {#each { length: 6 }, i (i)}
            <li class="flex gap-3 px-4 py-3" aria-hidden="true">
              <span class="size-8 shrink-0 rounded-md bg-muted motion-safe:animate-pulse"></span>
              <span class="flex flex-1 flex-col gap-2 py-1">
                <span class="h-3 w-3/4 rounded-sm bg-muted motion-safe:animate-pulse"></span>
                <span class="h-3 w-1/2 rounded-sm bg-muted motion-safe:animate-pulse"></span>
              </span>
            </li>
          {/each}
        {:else if listFailed}
          <li class="flex flex-col items-center gap-3 px-4 py-8 text-center text-sm text-muted-foreground">
            The jobs could not load.
            <Button variant="secondary" size="sm" onclick={() => selected && loadJobs(selected)}>Try again</Button>
          </li>
        {:else if !listLoading && jobs.length === 0}
          <li class="px-4 py-8 text-center text-sm text-muted-foreground">No open jobs here for this search.</li>
        {/if}
        {#each jobs as job (job.public_slug)}
          <li>
            <a
              href="{site}/jobs/{job.public_slug}"
              class="flex gap-3 px-4 py-3 transition-colors hover:bg-accent/60 focus-visible:bg-accent/60 focus-visible:outline-none"
            >
              <EntityLogo
                name={job.company || 'Unknown company'}
                src={companyLogoUrl(job.company) ?? undefined}
                shape="square"
                size="sm"
              />
              <span class="min-w-0 flex-1">
                <span class="block truncate text-sm font-medium text-foreground">{job.title}</span>
                <span class="block truncate text-sm text-muted-foreground"
                  >{job.company}{job.location ? ` · ${job.location}` : ''}</span
                >
                <span class="block text-xs text-muted-foreground">{timeAgo(job.posted_at, locale())}</span>
              </span>
            </a>
          </li>
        {/each}
      </ul>
      {#if metroTotal > 0}
        <div class="border-t border-border p-3">
          <Button variant="primary" size="lg" href={allJobsHref} class="w-full">
            <span class="truncate">All {metroTotal.toLocaleString(locale())} jobs in {metroName(selected)}</span>
            <ArrowUpRight class="size-4 shrink-0" />
          </Button>
        </div>
      {/if}
    </aside>
  {/if}
</div>

<!-- eslint-enable svelte/no-navigation-without-resolve -->

<style>
  /* The glass material for everything that floats over the map: a translucent card that
     blurs the map beneath it. Reduced transparency and increased contrast get the opaque card. */
  .glass,
  .job-map :global(.maplibregl-ctrl-group),
  .job-map :global(.maplibregl-ctrl.maplibregl-ctrl-attrib) {
    background-color: color-mix(in oklab, var(--card) 82%, transparent);
    -webkit-backdrop-filter: blur(24px) saturate(1.4);
    backdrop-filter: blur(24px) saturate(1.4);
  }
  @media (prefers-reduced-transparency: reduce), (prefers-contrast: more) {
    .glass,
    .job-map :global(.maplibregl-ctrl-group),
    .job-map :global(.maplibregl-ctrl.maplibregl-ctrl-attrib) {
      background-color: var(--card);
      -webkit-backdrop-filter: none;
      backdrop-filter: none;
    }
  }

  /* MapLibre's zoom buttons, restyled to match the pill and panel. */
  .job-map :global(.maplibregl-ctrl-group:not(:empty)) {
    border: 1px solid var(--border);
    border-radius: var(--radius-xl);
    box-shadow: var(--shadow-lg);
    overflow: hidden;
  }
  .job-map :global(.maplibregl-ctrl-group button) {
    width: 2.75rem;
    height: 2.75rem;
  }
  .job-map :global(.maplibregl-ctrl-group button + button) {
    border-top-color: var(--border);
  }
  .job-map :global(.maplibregl-ctrl-group button:not(:disabled):hover) {
    background-color: var(--accent);
  }
  .job-map :global(.maplibregl-ctrl.maplibregl-ctrl-attrib) {
    color: var(--muted-foreground);
  }
  .job-map :global(.maplibregl-ctrl-attrib a) {
    color: inherit;
  }
  /* MapLibre draws its control glyphs dark for a white button. */
  :global(.dark) .job-map :global(.maplibregl-ctrl-icon),
  :global(.dark) .job-map :global(.maplibregl-ctrl-attrib-button) {
    filter: invert(1);
  }
  @media (min-width: 640px) {
    .job-map :global(.maplibregl-ctrl-group button) {
      width: 2rem;
      height: 2rem;
    }
  }

  /* The map's controls and attribution stay clear of the open panel: beside it on a
     wide screen, above the bottom sheet's resting height on a phone. */
  .job-map :global(.maplibregl-ctrl-bottom-right),
  .job-map :global(.maplibregl-ctrl-bottom-left) {
    transition:
      right 250ms ease-in-out,
      bottom 250ms ease-in-out;
  }
  @media (max-width: 639.98px) {
    .job-map.panel-open :global(.maplibregl-ctrl-bottom-right),
    .job-map.panel-open :global(.maplibregl-ctrl-bottom-left) {
      bottom: 50%;
    }
  }
  @media (min-width: 640px) {
    .job-map.panel-open :global(.maplibregl-ctrl-bottom-right) {
      right: calc(24rem + var(--spacing-3));
    }
  }
  @media (prefers-reduced-motion: reduce) {
    .job-map :global(.maplibregl-ctrl-bottom-right),
    .job-map :global(.maplibregl-ctrl-bottom-left) {
      transition: none;
    }
  }
</style>
