<script lang="ts" generics="T extends string">
  import { tablist } from '#lib/actions/tablist.js';

  // The billing-interval switch over a set of plan cards. The cards are its tabpanel, so the
  // caller gives that element the id `panelId` and labels it with `${panelId}-tab-${active}`.
  // `saving` is a whole percentage against paying monthly; zero shows no badge.
  const {
    tabs,
    active,
    onSelect,
    panelId,
  }: {
    tabs: readonly { id: T; label: string; saving: number }[];
    active: T | undefined;
    onSelect: (id: T) => void;
    panelId: string;
  } = $props();
</script>

<div class="flex justify-center">
  <div
    class="inline-flex rounded-lg border border-border p-1"
    role="tablist"
    aria-label="Billing interval"
    use:tablist={active}
  >
    {#each tabs as t (t.id)}
      <button
        type="button"
        role="tab"
        id="{panelId}-tab-{t.id}"
        aria-selected={active === t.id}
        aria-controls={panelId}
        class="rounded-md px-4 py-1.5 text-sm font-medium {active === t.id
          ? 'bg-secondary text-foreground shadow-xs'
          : 'text-muted-foreground'}"
        onclick={() => onSelect(t.id)}
      >
        {t.label}
        {#if t.saving > 0}
          <!-- The saving is the reason to pick this tab, so it gets the accent, not a fade. -->
          <span class="ml-1 rounded-full bg-brand-muted px-1.5 py-0.5 text-xs font-semibold text-brand-strong"
            >−{t.saving}%</span
          >
        {/if}
      </button>
    {/each}
  </div>
</div>
