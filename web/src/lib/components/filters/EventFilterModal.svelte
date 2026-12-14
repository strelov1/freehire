<script lang="ts">
  import {
    EVENT_FACETS,
    EVENT_RAIL_GROUPS,
    StagedEventFilters,
    type EventFilterStore,
  } from '#lib/eventFilters.svelte.js';
  import { railFacetSearchItems, type FilterSearchHit } from '#lib/filterSearch.js';
  import type { RailEntry, RailSection } from '#lib/filterSections.js';
  import type { FacetCounts } from '#lib/types.js';
  import FacetSection from '../facets/FacetSection.svelte';
  import FilterModalShell from './FilterModalShell.svelte';

  // The event list's All-filters modal over the shared FilterModalShell — the event
  // counterpart of CompanyFilterModal. Every event facet is a plain include-only
  // control, one rail pane each; edits are staged and applied together.
  let { store, open = false, onClose }: { store: EventFilterStore; open?: boolean; onClose: () => void } = $props();

  const staged = new StagedEventFilters();

  const rail: RailEntry[] = EVENT_RAIL_GROUPS.map((g) => ({
    key: g.key,
    label: g.label,
    section: 'FILTERS',
    kind: 'facet',
  }));
  const sections: RailSection[] = ['FILTERS'];
  const searchItems = railFacetSearchItems(EVENT_FACETS, EVENT_RAIL_GROUPS);

  const entryCount = (e: RailEntry) => staged.facet(e.key).include.length;

  const searchSelection = (hit: FilterSearchHit) => ({
    included: !!hit.param && hit.value != null && staged.facet(hit.param).include.includes(hit.value),
    excluded: false,
    excludable: false,
  });

  function onSearchToggle(hit: FilterSearchHit) {
    if (hit.param && hit.value != null) staged.pick(hit.param, hit.value);
  }
</script>

<FilterModalShell
  {open}
  {onClose}
  title="All filters"
  {rail}
  {sections}
  {staged}
  {entryCount}
  seed={() => staged.seed(store.value)}
  apply={() => staged.commit(store)}
  applyLabel="Show results"
  {pane}
  {searchItems}
  {onSearchToggle}
  {searchSelection}
/>

{#snippet pane(entry: RailEntry, _live: FacetCounts | null)}
  {@const def = EVENT_FACETS.find((d) => d.param === entry.key)}
  {#if def}<FacetSection {def} store={staged} expand />{/if}
{/snippet}
