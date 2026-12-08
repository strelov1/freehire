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
  import { EntityLogo } from '#lib/ui/index.js';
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

  let selected = $state<string | null>(page.url.searchParams.get('metro'));
  let jobs = $state<Job[]>([]);
  let metroTotal = $state(0);
  let listLoading = $state(false);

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
    listLoading = true;
    try {
      const res = await api.searchJobs(metroSearchParams(applied, metro), LIST_LIMIT, 0);
      if (token !== listToken) return;
      jobs = res.items;
      metroTotal = res.total ?? res.items.length;
    } catch {
      if (token === listToken) jobs = [];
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
  function token(name: string): string {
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
      const fill = token('--chart-1');
      const ink = token('--foreground');
      const halo = token('--background');

      map = new maplibregl.Map({
        container,
        style: dark ? STYLE.dark : STYLE.light,
        center: [view.lng, view.lat],
        zoom: view.zoom,
        attributionControl: { compact: true },
        dragRotate: false,
        pitchWithRotate: false,
      });
      map.touchZoomRotate.disableRotation();
      map.addControl(new maplibregl.NavigationControl({ showCompass: false }), 'bottom-right');
      map.addControl(new maplibregl.GeolocateControl({ fitBoundsOptions: { maxZoom: 9 } }), 'bottom-right');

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
            'circle-opacity': 0.7,
            'circle-stroke-color': fill,
            'circle-stroke-width': 1.5,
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
            'circle-opacity': 0,
            'circle-stroke-color': ink,
            'circle-stroke-width': 2.5,
            'circle-radius': ['interpolate', ['linear'], ['sqrt', count], 1, 7, 30, 16, 300, 36, 1500, 62],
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
</script>

<!-- eslint-disable svelte/no-navigation-without-resolve -- links leave the map host for the
     main site's absolute origin (siteOrigin), which resolve() cannot build. -->
<div class="fixed inset-0 z-40 bg-background">
  <!-- maplibre-gl.css makes its container position:relative, so the container fills a
       positioned wrapper rather than carrying inset-0 itself. -->
  <div class="absolute inset-0">
    <div bind:this={container} class="h-full w-full" aria-label="Map of open jobs by city"></div>
  </div>

  <div class="pointer-events-none absolute inset-x-0 top-0 flex flex-col gap-2 p-3 pt-safe sm:max-w-md">
    <div class="pointer-events-auto flex items-center gap-2 rounded-xl border border-border bg-card p-1.5 shadow-sm">
      <a href={site + '/'} class="shrink-0 px-2 text-sm font-bold text-foreground" aria-label="freehire home">
        freehire
      </a>
      <form class="flex min-w-0 flex-1 items-center gap-1" role="search" onsubmit={submit}>
        <label class="sr-only" for="job-map-q">Search jobs on the map</label>
        <input
          id="job-map-q"
          type="search"
          bind:value={query}
          placeholder="Role, skill or company"
          autocomplete="off"
          class="min-w-0 flex-1 bg-transparent px-2 py-1.5 text-foreground outline-none placeholder:text-muted-foreground"
        />
        {#if query}
          <button
            type="button"
            class="rounded-md p-1.5 text-muted-foreground hover:bg-accent"
            aria-label="Clear search"
            onclick={clearQuery}
          >
            <X class="size-4" />
          </button>
        {/if}
        <button type="submit" class="rounded-md p-1.5 text-muted-foreground hover:bg-accent" aria-label="Search">
          <Search class="size-4" />
        </button>
      </form>
    </div>
    <p
      class="pointer-events-auto w-fit rounded-lg bg-card/90 px-2.5 py-1 text-xs text-muted-foreground shadow-sm"
      aria-live="polite"
    >
      {#if failed}
        The map could not load jobs. Try again in a moment.
      {:else if total === null}
        Loading jobs…
      {:else}
        {placed.toLocaleString(locale())} jobs in cities on the map · {total.toLocaleString(locale())} open in total
      {/if}
    </p>
  </div>

  {#if selected}
    <aside
      class="absolute inset-x-0 bottom-0 flex h-1/2 flex-col rounded-t-2xl border border-border bg-card shadow-lg pb-safe sm:inset-x-auto sm:top-3 sm:right-3 sm:bottom-3 sm:h-auto sm:w-96 sm:rounded-2xl"
      aria-label="Jobs in {metroName(selected)}"
    >
      <header class="flex items-start justify-between gap-2 border-b border-border p-4">
        <div class="min-w-0">
          <h2 class="truncate text-lg font-semibold text-foreground">{metroName(selected)} area</h2>
          <p class="text-sm text-muted-foreground">
            {listLoading
              ? 'Loading…'
              : `${metroTotal.toLocaleString(locale())} open jobs${applied ? ` for “${applied}”` : ''}`}
          </p>
        </div>
        <button
          type="button"
          class="rounded-md p-1.5 text-muted-foreground hover:bg-accent"
          aria-label="Close"
          onclick={() => select(null)}
        >
          <X class="size-4" />
        </button>
      </header>
      <ul class="min-h-0 flex-1 divide-y divide-border overflow-y-auto">
        {#each jobs as job (job.public_slug)}
          <li>
            <a href="{site}/jobs/{job.public_slug}" class="flex gap-3 p-4 hover:bg-accent/50">
              <EntityLogo
                name={job.company || 'Unknown company'}
                src={companyLogoUrl(job.company) ?? undefined}
                shape="square"
                size="sm"
              />
              <span class="min-w-0 flex-1">
                <span class="block truncate font-medium text-foreground">{job.title}</span>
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
        <a
          href={allJobsHref}
          class="flex items-center justify-center gap-1 border-t border-border p-3 text-sm font-medium text-foreground hover:bg-accent/50"
        >
          All {metroTotal.toLocaleString(locale())} jobs in {metroName(selected)}
          <ArrowUpRight class="size-4" />
        </a>
      {/if}
    </aside>
  {/if}
</div>
<!-- eslint-enable svelte/no-navigation-without-resolve -->
