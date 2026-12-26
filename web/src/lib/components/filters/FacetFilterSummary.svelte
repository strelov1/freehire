<script lang="ts">
  import type { FacetDef, FacetStore } from '#lib/facets.js';
  import FilterSummaryShell, { type SummaryGroup } from './FilterSummaryShell.svelte';

  // The filter sidebar of a directory list (companies, events): a summary of the applied
  // facets as chips, over the reusable FilterSummaryShell (the counterpart of FilterSummary).
  // These facets are include-only and flat (one group per facet); removing a chip applies
  // immediately. `onOpen` opens the list's filter modal.
  let {
    facets,
    store,
    onOpen,
  }: {
    facets: FacetDef[];
    store: Pick<FacetStore, 'facet' | 'remove'> & { active: number; clear(): void };
    onOpen: () => void;
  } = $props();

  function valueLabel(def: FacetDef, value: string): string {
    return def.options?.find((o) => o.value === value)?.label ?? value;
  }

  const groups = $derived.by((): SummaryGroup[] =>
    facets
      .map((def) => ({
        label: def.label,
        chips: store.facet(def.param).include.map((v) => ({
          key: `${def.param}:${v}`,
          text: valueLabel(def, v),
          exclude: false,
          remove: () => store.remove(def.param, v),
        })),
      }))
      .filter((g) => g.chips.length > 0),
  );
</script>

<FilterSummaryShell {groups} active={store.active} onReset={() => store.clear()} {onOpen} />
