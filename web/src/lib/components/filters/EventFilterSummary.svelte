<script lang="ts">
  import type { FacetDef } from '#lib/facets.js';
  import { EVENT_FACETS, type EventFilterStore } from '#lib/eventFilters.svelte.js';
  import FilterSummaryShell, { type SummaryGroup } from './FilterSummaryShell.svelte';

  // The event list's filter sidebar: the applied facets as removable chips over the
  // shared FilterSummaryShell — the event counterpart of CompanyFilterSummary. `onOpen`
  // opens EventFilterModal.
  let { store, onOpen }: { store: EventFilterStore; onOpen: () => void } = $props();

  const valueLabel = (def: FacetDef, value: string) => def.options?.find((o) => o.value === value)?.label ?? value;

  const groups = $derived.by((): SummaryGroup[] =>
    EVENT_FACETS.map((def) => ({
      label: def.label,
      chips: store.facet(def.param).include.map((v) => ({
        key: `${def.param}:${v}`,
        text: valueLabel(def, v),
        exclude: false,
        remove: () => store.remove(def.param, v),
      })),
    })).filter((g) => g.chips.length > 0),
  );
</script>

<FilterSummaryShell {groups} active={store.active} onReset={() => store.clear()} {onOpen} />
