<script lang="ts">
  import { ChevronDown, Globe, MapPin, Search, X } from '@lucide/svelte';
  import { SvelteSet } from 'svelte/reactivity';
  import { countryLabel, REGION_UNSPECIFIED, type FacetStore, type JobModifierStore } from '#lib/facets.js';
  import { REGION_LABELS } from '#lib/labels.js';
  import { COUNTRY_REGION_MAP } from '#lib/generated/contracts.js';
  import type { FacetCounts } from '#lib/types.js';
  import { Chip, CountryFlag } from '#lib/ui/index.js';
  import { pillClass, pillPressed, pillTitle } from '../facets/pill';
  import PillMeta from '../facets/PillMeta.svelte';
  import { metroLabel } from '#lib/metro.js';
  import { isAuthenticated } from '#lib/auth.svelte.js';
  import { profileStore } from '#lib/profile.svelte.js';
  import { eligibleForMeValues, isEligibleForMeOn, resolveGeoSource } from '#lib/eligibleForMe.js';
  import { COUNTRIES_ONLY_LABEL } from '#lib/filters.js';

  // Location pane: a region → country tree plus a flat, searchable Cities list.
  // The country tree is built from the exported country→region map, scoped to what
  // actually has jobs via the live facet distribution. Cities are a large LLM-open
  // vocabulary with no reliable country link, so they aren't nested under countries —
  // they live in one clear Cities section (busiest first, the rest via search).
  // Selecting at any level stages the existing regions/countries/cities params.
  let { store, counts = null }: { store: FacetStore & Partial<JobModifierStore>; counts?: FacetCounts | null } =
    $props();
  const locationHelpId = $props.id();

  // The job stores carry the country-only modifier; the company/talent ones do not, so the
  // checkbox is simply absent there.
  const countryOnly = $derived(
    store.value && store.setCountriesOnly
      ? { value: store.value, set: (on: boolean) => store.setCountriesOnly?.(on) }
      : null,
  );

  let query = $state('');
  const expandedRegions = new SvelteSet<string>();

  const regionCount = (code: string) => counts?.facets?.regions?.[code] ?? 0;
  const countryCounts = $derived(counts?.facets?.countries ?? {});
  const cityCounts = $derived(counts?.facets?.cities ?? {});
  const metroCounts = $derived(counts?.facets?.metros ?? {});

  // regions/countries/cities are excludable: each pill cycles off → include →
  // exclude → off. The `*Sel` unions drive the "kept visible / has selection" logic;
  // the per-facet include/exclude sets drive each pill's state and style.
  const regionF = $derived(store.facet('regions'));
  const countryF = $derived(store.facet('countries'));
  const cityF = $derived(store.facet('cities'));
  const regionSel = $derived([...regionF.include, ...regionF.exclude]);
  const countrySel = $derived([...countryF.include, ...countryF.exclude]);
  const citySel = $derived([...cityF.include, ...cityF.exclude]);
  const metroF = $derived(store.facet('metros'));
  const metroSel = $derived([...metroF.include, ...metroF.exclude]);

  // region code → countries to show, busiest first. Built from the live distribution
  // plus any currently-selected country, so a selected country stays visible (and
  // deselectable) even when the current filters give it a zero count.
  const countriesByRegion = $derived.by(() => {
    const out: Record<string, string[]> = {};
    const add = (code: string) => {
      const r = (COUNTRY_REGION_MAP as Record<string, string>)[code];
      if (!r) return;
      (out[r] ??= []).push(code);
    };
    for (const code of Object.keys(countryCounts)) add(code);
    for (const code of countrySel) if (!countryCounts[code]) add(code);
    for (const arr of Object.values(out)) arr.sort((a, b) => (countryCounts[b] ?? 0) - (countryCounts[a] ?? 0));
    return out;
  });

  // The macro-regions are always shown (a stable list, like the old region facet), so
  // the pane is never empty — even before the first facet-count fetch resolves. `global`
  // is pulled out: no country maps to it, so it has nothing to drill into and renders as
  // a flat pill (see flatRegions) rather than an empty accordion.
  const regions = Object.keys(REGION_LABELS).filter((r) => r !== 'global');

  // Country-less region pills shown flat above the tree: the "anywhere" macro-bucket
  // (global) and the "no resolved geography" sentinel (REGION_UNSPECIFIED → "Not
  // specified"). Neither drills into countries, so both stay as one-click pills.
  const flatRegions = ['global', REGION_UNSPECIFIED];

  // Cities to show: the distribution plus any selected city (kept visible at zero
  // count), busiest first.
  const allCities = $derived.by(() => {
    const set = new Set([...Object.keys(cityCounts), ...citySel]);
    return [...set].sort((a, b) => (cityCounts[b] ?? 0) - (cityCounts[a] ?? 0));
  });
  const CITY_LIMIT = 18;

  const allMetros = $derived.by(() => {
    const set = new Set([...Object.keys(metroCounts), ...metroSel]);
    return [...set].sort((a, b) => (metroCounts[b] ?? 0) - (metroCounts[a] ?? 0));
  });
  const METRO_LIMIT = 12;

  const q = $derived(query.trim().toLowerCase());
  const regionLabel = (code: string) => (code === REGION_UNSPECIFIED ? 'Not specified' : (REGION_LABELS[code] ?? code));
  const matchRegion = (code: string) => !q || regionLabel(code).toLowerCase().includes(q);
  const matchCountry = (code: string) => !q || countryLabel(code).toLowerCase().includes(q);
  const matchCity = (city: string) => !q || city.toLowerCase().includes(q);
  const matchMetro = (m: string) => !q || metroLabel(m).toLowerCase().includes(q);

  const fmt = (n: number) => n.toLocaleString('en-US');

  const cityMatches = $derived(allCities.filter(matchCity));
  const metroMatches = $derived(allMetros.filter(matchMetro));
  const metrosShown = $derived(q ? metroMatches : metroMatches.slice(0, METRO_LIMIT));
  const citiesShown = $derived(q ? cityMatches : cityMatches.slice(0, CITY_LIMIT));

  // Regions to render, each with its matching countries. While searching, a region is
  // dropped unless its own name matches or it still has a matching country (its "All
  // region" pill then hides — see nameMatch); with no query every region stays.
  const visibleRegions = $derived(
    regions
      .map((region) => ({
        region,
        countryCodes: (countriesByRegion[region] ?? []).filter(matchCountry),
        nameMatch: matchRegion(region),
      }))
      .filter((r) => r.nameMatch || r.countryCodes.length),
  );

  // Flat pills hide during a search unless their own label matches the query.
  const visibleFlatRegions = $derived(flatRegions.filter(matchRegion));

  // Selected-location chips, shown above the tree: included first, then excluded,
  // across regions → countries → cities. Each chip removes its value outright (not a
  // cycle) so the X is a one-click clear. Same shape/style as the sidebar summary.
  type GeoChip = { key: string; label: string; exclude: boolean; remove: () => void };
  const selectedChips = $derived.by((): GeoChip[] => {
    const out: GeoChip[] = [];
    const push = (param: string, values: string[], label: (v: string) => string, exclude: boolean) => {
      for (const v of values)
        out.push({ key: `${param}:${v}`, label: label(v), exclude, remove: () => store.remove(param, v) });
    };
    push('regions', regionF.include, regionLabel, false);
    push('countries', countryF.include, countryLabel, false);
    push('metros', metroF.include, metroLabel, false);
    push('cities', cityF.include, (city) => city, false);
    push('regions', regionF.exclude, regionLabel, true);
    push('countries', countryF.exclude, countryLabel, true);
    push('metros', metroF.exclude, metroLabel, true);
    push('cities', cityF.exclude, (city) => city, true);
    return out;
  });

  const hasGeo = $derived(regionSel.length + countrySel.length + metroSel.length + citySel.length > 0);
  function clearGeo() {
    store.clearFacet('regions');
    store.clearFacet('countries');
    store.clearFacet('metros');
    store.clearFacet('cities');
  }

  // "Use my location" composes existing `countries`/`regions` include values (see
  // eligibleForMe.ts). The country/region source follows a fixed precedence —
  // the signed-in profile's stated country first, then the macro-region the existing
  // geo-default-scope endpoint derives from the visitor's edge country header — and
  // resolves to nothing for a visitor neither source can place, in which case the pill
  // renders disabled instead of staging an empty or wrong narrowing.
  let edgeRegion = $state<string | null>(null);
  let edgeRegionRequested = false;

  const profileCountry = $derived(profileStore.profile?.location_preferences?.base?.country ?? null);
  const geoSource = $derived(resolveGeoSource(profileCountry, edgeRegion));
  const eligibleValues = $derived(eligibleForMeValues(geoSource));
  const eligibleOn = $derived(isEligibleForMeOn(geoSource, countryF.include, regionF.include));
  const locationName = $derived(
    geoSource?.kind === 'country' ? countryLabel(geoSource.code) : geoSource ? regionLabel(geoSource.code) : null,
  );

  // Only asks the edge for a region when the profile can't already answer with a
  // country: a signed-in candidate with a stated base country never needs it, so this
  // skips the request entirely rather than fetching a value nothing will use.
  //
  // Waits on the `ensureLoaded()` promise itself rather than polling the reactive
  // `profileStore.loaded` flag: `loaded` only ever flips to `true` on a SUCCESSFUL
  // load (see UserResource — a failed load leaves it `false` forever, with no retry
  // scheduled), so gating on it would leave a signed-in visitor whose profile fetch
  // failed stuck with the pill disabled for the whole session. `ensureLoaded()`
  // itself always resolves, success or failure, which is exactly the "wait until we
  // know one way or the other" signal this needs.
  $effect(() => {
    if (edgeRegionRequested || profileCountry) return;
    edgeRegionRequested = true;
    (async () => {
      if (isAuthenticated()) await profileStore.ensureLoaded();
      if (profileStore.profile?.location_preferences?.base?.country) return;
      try {
        const res = await fetch('/geo/region');
        edgeRegion = res.ok ? ((await res.json()) as { region: string | null }).region : null;
      } catch {
        edgeRegion = null;
      }
    })();
  });

  function toggleEligibleForMe() {
    if (!geoSource) return;
    if (eligibleOn) {
      for (const c of eligibleValues.countries) store.remove('countries', c);
      for (const r of eligibleValues.regions) store.remove('regions', r);
    } else {
      for (const c of eligibleValues.countries) store.add('countries', c);
      for (const r of eligibleValues.regions) store.add('regions', r);
    }
  }
</script>

<div class="mb-2 flex min-h-6 items-center justify-between gap-2">
  <h3 class="text-sm font-semibold tracking-tight">Location</h3>
  {#if hasGeo}
    <button
      type="button"
      onclick={clearGeo}
      title="Clear Location"
      aria-label="Clear Location"
      class="relative flex size-5 items-center justify-center rounded-full text-muted-foreground transition-colors after:absolute after:-inset-0.5 hover:bg-accent hover:text-foreground"
    >
      <X class="size-3.5" />
    </button>
  {/if}
</div>

<div
  class="mb-4 flex items-center gap-2 rounded-lg border border-input px-3 focus-within:ring-2 focus-within:ring-ring"
>
  <Search class="size-4 shrink-0 text-muted-foreground" />
  <input
    bind:value={query}
    placeholder="Search country or city…"
    aria-label="Search country or city"
    class="h-9 w-full bg-transparent text-sm outline-none placeholder:text-muted-foreground"
  />
</div>

{#if selectedChips.length}
  <div class="mb-4 flex flex-wrap gap-1.5 border-b border-border pb-3">
    {#each selectedChips as chip (chip.key)}
      <Chip
        variant={chip.exclude ? 'destructive' : 'brand'}
        class={`gap-1 py-1 pr-1.5 ${chip.exclude ? 'line-through' : ''}`}
      >
        {chip.label}{#if chip.exclude}<span class="sr-only">, excluded</span>{/if}
        <button
          type="button"
          aria-label={chip.exclude ? `Remove excluded ${chip.label}` : `Remove ${chip.label}`}
          onclick={chip.remove}
          class="relative inline-flex opacity-70 transition-opacity after:absolute after:-inset-1.5 hover:opacity-100"
        >
          <X class="size-3" />
        </button>
      </Chip>
    {/each}
  </div>
{/if}

{#if countryOnly && countryF.include.length > 0}
  <!-- Only beside an included country: it modifies that facet, and the client never sends
       it alone (see appliesCountriesOnly). -->
  <div class="mb-4">
    <label class="flex cursor-pointer items-start gap-2 text-sm">
      <input
        type="checkbox"
        class="mt-0.5 size-4 rounded border-border"
        checked={countryOnly.value.countriesOnly}
        onchange={(e) => countryOnly.set(e.currentTarget.checked)}
      />
      <span>
        {COUNTRIES_ONLY_LABEL}
        <span class="mt-0.5 block text-xs text-muted-foreground">
          Hides postings available in many countries, like worldwide remote roles.
        </span>
      </span>
    </label>
  </div>
{/if}

{#if geoSource || visibleFlatRegions.length}
  <div class="mb-3">
    <button
      type="button"
      onclick={toggleEligibleForMe}
      disabled={!geoSource}
      aria-pressed={eligibleOn}
      aria-describedby={locationHelpId}
      class={[
        pillClass(eligibleOn, false, 'inline-flex items-center gap-1.5 px-3 py-1.5 text-sm'),
        !geoSource && 'cursor-not-allowed opacity-50',
      ]}
    >
      <MapPin class="size-4 shrink-0" aria-hidden="true" />
      Use my location
    </button>
    <p id={locationHelpId} class="mt-1 text-xs text-muted-foreground">
      {#if locationName}
        Includes jobs tagged {locationName}, worldwide jobs, and jobs with an unknown location.
      {:else}
        We couldn't determine your location. Choose a country or region below.
      {/if}
    </p>
  </div>
  <div class="mb-1 flex flex-wrap gap-2 border-b border-border pb-3">
    {#each visibleFlatRegions as code (code)}
      {@const rExc = regionF.exclude.includes(code)}
      {@const rInc = regionF.include.includes(code)}
      <button
        type="button"
        onclick={() => store.cycle('regions', code)}
        aria-pressed={pillPressed(rInc, rExc)}
        title={pillTitle(rInc, rExc, true)}
        class={pillClass(rInc || rExc, rExc, 'inline-flex items-center gap-1.5 px-3 py-1.5 text-sm')}
      >
        {#if code === 'global'}<Globe class="size-4 shrink-0" aria-hidden="true" />{/if}
        {regionLabel(code)}<PillMeta included={rInc} excluded={rExc} />
      </button>
    {/each}
  </div>
{/if}

{#each visibleRegions as { region, countryCodes, nameMatch }, i (region)}
  {@const isOpen = expandedRegions.has(region) || !!q}
  <!-- Separate consecutive regions with a top border, but not the first one:
       `first:` (`:first-child`) can't be used here — the region rows aren't the
       first child of the pane (search input, chips and the region pills precede
       them), so it never matched and its top border doubled up with the pills'
       border-b. Gate on the loop index instead. -->
  <div class={i > 0 ? 'border-t border-border' : ''}>
    <!-- The button sits inside the heading, not around it: a button's content may not
         hold a heading. The count gets a hidden separator so the name does not read as
         "Europe1,234". -->
    <h3 class="text-sm font-semibold tracking-tight">
      <button
        type="button"
        class="flex w-full items-center gap-2 py-3"
        aria-expanded={isOpen}
        onclick={() => (expandedRegions.has(region) ? expandedRegions.delete(region) : expandedRegions.add(region))}
      >
        <ChevronDown
          class={['size-4 text-muted-foreground transition-transform', !isOpen && '-rotate-90']}
          aria-hidden="true"
        />
        {REGION_LABELS[region] ?? region}
        {#if regionCount(region)}
          <span class="text-xs font-normal text-muted-foreground">
            <span class="sr-only">,</span>{fmt(regionCount(region))}
          </span>
        {/if}
      </button>
    </h3>

    {#if isOpen}
      {@const rExc = regionF.exclude.includes(region)}
      {@const rInc = regionF.include.includes(region)}
      <div class="flex flex-wrap gap-2 pb-3">
        {#if nameMatch}
          <button
            type="button"
            onclick={() => store.cycle('regions', region)}
            aria-pressed={pillPressed(rInc, rExc)}
            title={pillTitle(rInc, rExc, true)}
            class={pillClass(rInc || rExc, rExc, 'px-3 py-1.5 text-sm')}
          >
            All {REGION_LABELS[region] ?? region}<PillMeta included={rInc} excluded={rExc} />
          </button>
        {/if}
        {#each countryCodes as code (code)}
          {@const cExc = countryF.exclude.includes(code)}
          {@const cInc = countryF.include.includes(code)}
          <button
            type="button"
            onclick={() => store.cycle('countries', code)}
            aria-pressed={pillPressed(cInc, cExc)}
            title={pillTitle(cInc, cExc, true)}
            class={pillClass(cInc || cExc, cExc, 'inline-flex items-center gap-1.5 px-3 py-1.5 text-sm')}
          >
            <!-- Decorative here: the flag's own label is the country name printed beside it. -->
            <span aria-hidden="true" class="contents">
              <CountryFlag {code} label={countryLabel(code)} class="text-base" />
            </span>
            {countryLabel(code)}<PillMeta included={cInc} excluded={cExc} />
          </button>
        {/each}
      </div>
    {/if}
  </div>
{/each}

{#if metrosShown.length}
  <div class="border-t border-border pt-3">
    <div class="mb-2 text-sm font-semibold tracking-tight">Metro areas</div>
    <div class="flex flex-wrap gap-2">
      {#each metrosShown as metro (metro)}
        {@const mExc = metroF.exclude.includes(metro)}
        {@const mInc = metroF.include.includes(metro)}
        <button
          type="button"
          onclick={() => store.cycle('metros', metro)}
          aria-pressed={pillPressed(mInc, mExc)}
          title={pillTitle(mInc, mExc, true)}
          class={pillClass(mInc || mExc, mExc, 'px-3 py-1.5 text-sm')}
        >
          {metroLabel(metro)}<PillMeta included={mInc} excluded={mExc} />
        </button>
      {/each}
    </div>
  </div>
{/if}

{#if citiesShown.length}
  <div class="border-t border-border pt-3">
    <div class="mb-2 text-sm font-semibold tracking-tight">Cities</div>
    <div class="flex flex-wrap gap-2">
      {#each citiesShown as city (city)}
        {@const ctExc = cityF.exclude.includes(city)}
        {@const ctInc = cityF.include.includes(city)}
        <button
          type="button"
          onclick={() => store.cycle('cities', city)}
          aria-pressed={pillPressed(ctInc, ctExc)}
          title={pillTitle(ctInc, ctExc, true)}
          class={pillClass(ctInc || ctExc, ctExc, 'px-3 py-1.5 text-sm')}
        >
          {city}<PillMeta included={ctInc} excluded={ctExc} />
        </button>
      {/each}
    </div>
    {#if !q && cityMatches.length > citiesShown.length}
      <p class="mt-2 text-xs text-muted-foreground">Type above to search {fmt(cityMatches.length)} cities.</p>
    {/if}
  </div>
{/if}
