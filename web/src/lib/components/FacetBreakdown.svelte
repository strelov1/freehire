<script lang="ts">
  import { dynamicLabel, languageFlag, type FacetDef } from '#lib/facets.js';
  import { CountryFlag } from '#lib/ui/index.js';
  import type { FilterStore } from '#lib/filters.js';

  // One facet's distribution as a horizontal bar chart. `dist` is the value→count
  // map for this facet (from the analytics endpoint); clicking a bar toggles that
  // value in the shared filter store, which drives the drill-down.
  let { def, dist, store }: { def: FacetDef; dist: Record<string, number> | undefined; store: FilterStore } = $props();

  // Cap the rows shown per facet — high-cardinality facets (skills, countries)
  // can carry hundreds of values; the rest are summarized as "+N more".
  const TOP = 15;

  // value → label from the facet's option list; a dynamic facet (countries, job
  // language) has none, so its value is named the way the filter panel names it.
  const labels = $derived(new Map((def.options ?? []).map((o) => [o.value, o.label])));
  const label = (value: string) => labels.get(value) ?? (def.dynamic ? dynamicLabel(def.param, value) : value);
  function flag(value: string): string | undefined {
    if (def.param === 'countries') return value;
    if (def.param === 'posting_language') return languageFlag(value);
    return undefined;
  }

  // Entries sorted by count descending; bar widths scale to the top count.
  const entries = $derived(Object.entries(dist ?? {}).sort((a, b) => b[1] - a[1]));
  const shown = $derived(entries.slice(0, TOP));
  const hidden = $derived(entries.length - shown.length);
  const max = $derived(shown[0]?.[1] ?? 0);

  const selected = $derived(new Set(store.facet(def.param).include));
</script>

<section class="rounded-xl border border-border bg-card p-4">
  <h3 class="mb-3 text-sm font-semibold tracking-tight">{def.label}</h3>
  {#if shown.length === 0}
    <p class="text-xs text-muted-foreground">No data</p>
  {:else}
    <ul class="flex flex-col gap-1.5">
      {#each shown as [value, count] (value)}
        <li>
          <button
            type="button"
            onclick={() => store.pick(def.param, value)}
            aria-pressed={selected.has(value)}
            class={[
              'group relative flex w-full items-center justify-between gap-2 overflow-hidden rounded-md px-2 py-1 text-left text-sm transition-colors',
              selected.has(value) ? 'ring-1 ring-primary' : 'hover:bg-accent',
            ]}
          >
            <span
              class="pointer-events-none absolute inset-y-0 left-0 rounded-md bg-brand/10 transition-[width] group-hover:bg-brand/15"
              style:width={`${max > 0 ? (count / max) * 100 : 0}%`}
            ></span>
            <span class="relative flex min-w-0 items-center gap-1.5">
              {#if flag(value)}
                <span aria-hidden="true" class="shrink-0">
                  <CountryFlag code={flag(value) ?? ''} label={label(value)} />
                </span>
              {/if}
              <span class="truncate">{label(value)}</span>
            </span>
            <span class="relative shrink-0 font-medium tabular-nums text-muted-foreground">
              {count.toLocaleString()}
            </span>
          </button>
        </li>
      {/each}
    </ul>
    {#if hidden > 0}
      <p class="mt-2 text-xs text-muted-foreground">+{hidden.toLocaleString()} more</p>
    {/if}
  {/if}
</section>
