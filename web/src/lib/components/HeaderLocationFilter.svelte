<script lang="ts">
  import { afterNavigate, goto } from '$app/navigation';
  import { resolve } from '$app/paths';
  import { ChevronDown, Globe, House, Blend, Building } from '@lucide/svelte';
  import { WORK_MODE_OPTIONS, REGION_OPTIONS } from '#lib/locationOptions.js';
  import type { FacetStore, FacetOption } from '#lib/facets.js';
  import type { FacetCounts } from '#lib/types.js';
  import { summarizeScope, JOBS_SCOPE, COMPANIES_SCOPE } from '#lib/headerScope.js';
  import { pillClass, pillPressed, pillTitle } from './facets/pill';
  import PillMeta from './facets/PillMeta.svelte';
  import { must } from '#lib/utils.js';

  // The header's cross-cutting location filter — a scope-prefix trigger inside the
  // search box that opens a popover, in one of three modes:
  //   • jobs      — work-format pills + the full LocationPane, live-filtering the feed
  //   • companies — Region + Remote-hiring pills, live-filtering the company list
  //   • launcher  — listless pages: pills navigate to the jobs feed with that scope
  // jobs/companies drive the page's existing FacetStore (store.cycle/clearFacet), so
  // there is no new filter logic; launcher has no store and jumps to /jobs instead.
  let {
    variant = 'jobs',
    store,
    counts = null,
    inferred = false,
    open = $bindable(false),
  }: {
    variant?: 'jobs' | 'companies' | 'launcher';
    store?: FacetStore;
    counts?: FacetCounts | null;
    /** The geography was guessed from the visitor's IP country, not chosen. Said
     *  out loud, because a visitor who did not pick this scope has no other way to
     *  tell a small catalogue from a filtered one. */
    inferred?: boolean;
    /** Whether the popover is showing. Bindable, because the box that hosts it needs
     *  BOTH directions: it must put its own dropdown away when this opens, and put
     *  this away when it is focused.
     *
     *  Neither can be inferred from a click. This trigger lives INSIDE the search box's
     *  own element, so the box's click-away handler reads a click here as a click on
     *  itself — and the trigger stops the click propagating anyway. The other way round
     *  there is no click at all: `/` and Cmd+K focus the input from anywhere. Left to
     *  themselves both panels hang off the same header, overlapping. */
    open?: boolean;
  } = $props();

  let root = $state<HTMLElement | null>(null);

  // Launcher has no persisted selection, so its trigger stays the neutral label.
  const summary = $derived(
    store
      ? summarizeScope(store, variant === 'companies' ? COMPANIES_SCOPE : JOBS_SCOPE)
      : { icons: ['globe' as const], text: 'Location', extra: 0, label: 'Location' },
  );
  const ICONS = { globe: Globe, remote: House, hybrid: Blend, onsite: Building } as const;
  // The head geography and its roll-up as one string; either half can be empty (a
  // format with no geography draws its icon alone, worldwide draws the globe alone).
  const trailing = $derived([summary.text, summary.extra > 0 ? `+${summary.extra}` : ''].filter(Boolean).join(' '));

  // The accessible name carries the whole story, because the visual marking is a
  // dashed underline and an underline reads to nobody. It also names the way out —
  // a guessed scope the visitor cannot see themselves out of is worse than none.
  const triggerLabel = $derived(
    inferred ? `${summary.label} — guessed from your location, change or clear it here` : summary.label,
  );

  // Facets "Clear all" resets, per mode.
  const CLEAR_PARAMS = {
    jobs: ['work_mode', 'regions', 'countries', 'metros', 'cities'],
    companies: ['regions', 'remote_regions'],
    launcher: [],
  } as const;
  function clearAll() {
    if (!store) return;
    for (const p of CLEAR_PARAMS[variant]) store.clearFacet(p);
  }

  // Launcher pick: no list to filter in place, so land on the jobs feed with the
  // chosen facet applied (further tweaks are live there).
  function launch(param: string, value: string) {
    open = false;
    // eslint-disable-next-line svelte/no-navigation-without-resolve -- one facet appended to the resolved feed path
    void goto(`${resolve('/jobs')}?${param}=${encodeURIComponent(value)}`);
  }

  let trigger = $state<HTMLButtonElement | null>(null);

  // Escape puts the panel away from anywhere, and hands focus back to the trigger when
  // it was inside the panel — otherwise the focused pill unmounts and focus falls to
  // <body>, dropping a keyboard user at the top of the page.
  function onWindowKeydown(e: KeyboardEvent) {
    if (e.key !== 'Escape' || !open) return;
    const inside = !!root && root.contains(document.activeElement);
    open = false;
    if (inside) trigger?.focus();
  }

  function onWindowClick(e: MouseEvent) {
    if (open && root && !root.contains(e.target as Node)) open = false;
  }
  afterNavigate(({ shallow }) => {
    // SvelteKit 3 fires this for shallow routing too; a URL write is not a page change.
    if (!shallow) open = false;
  });
</script>

<svelte:window onclick={onWindowClick} onkeydown={onWindowKeydown} />

{#snippet storePills(param: string, options: FacetOption[])}
  {@const f = must(store, 'store').facet(param)}
  <div class="flex flex-wrap gap-2">
    {#each options as opt (opt.value)}
      {@const inc = f.include.includes(opt.value)}
      {@const exc = f.exclude.includes(opt.value)}
      <button
        type="button"
        onclick={() => must(store, 'store').cycle(param, opt.value)}
        aria-pressed={pillPressed(inc, exc)}
        title={pillTitle(inc, exc, true)}
        class={pillClass(inc || exc, exc, 'px-3 py-1.5 text-sm')}
      >
        {opt.label}<PillMeta included={inc} excluded={exc} />
      </button>
    {/each}
  </div>
{/snippet}

{#snippet navPills(param: string, options: FacetOption[])}
  <div class="flex flex-wrap gap-2">
    {#each options as opt (opt.value)}
      <button
        type="button"
        onclick={() => launch(param, opt.value)}
        class={pillClass(false, false, 'px-3 py-1.5 text-sm')}
      >
        {opt.label}
      </button>
    {/each}
  </div>
{/snippet}

<!-- `max-sm:static` hands the panel's containing block on a phone to the search box
     around this trigger (see the panel's classes below). -->
<div class="relative shrink-0 max-sm:static" bind:this={root}>
  <button
    bind:this={trigger}
    type="button"
    aria-haspopup="dialog"
    aria-expanded={open}
    aria-label={triggerLabel}
    title={triggerLabel}
    onclick={(e) => {
      // Stop the toggle's own click from reaching the window outside-handler, which
      // would otherwise immediately re-close the just-opened popover.
      e.stopPropagation();
      open = !open;
    }}
    class="flex items-center gap-1.5 text-sm text-muted-foreground transition-colors hover:text-foreground"
  >
    <!-- An avatar-stack of scope glyphs, same trick as CountryFlagStack: each icon laps
         over the previous one and wears a ring in the box's own background, so the pair
         reads as two marks rather than one tangle. Earlier icons sit on top, so the
         cluster reads left-to-right: format first, then geography. The lap is small —
         2px of a 16px glyph, against the flags' 0.4em — because a line icon is mostly
         the outline that names it, where a flag is a solid disc that survives being
         half covered. -->
    <span class="flex shrink-0 items-center">
      {#each summary.icons as name, i (name)}
        {@const Icon = ICONS[name]}
        <span
          class={['relative inline-flex rounded-full bg-background ring-2 ring-background', i > 0 && '-ml-0.5']}
          style:z-index={summary.icons.length - i}
        >
          <Icon class="size-4" />
        </span>
      {/each}
    </span>
    {#if trailing}
      <!-- A guessed scope wears a dashed underline: the convention for a value the
           page inferred rather than was told, and quiet enough to sit in a header. -->
      <span
        class={[
          'hidden max-w-40 truncate sm:inline',
          inferred && 'underline decoration-muted-foreground/40 decoration-dashed underline-offset-4',
        ]}
      >
        {trailing}
      </span>
    {/if}
    <ChevronDown class="size-3.5 shrink-0 opacity-60" />
  </button>

  {#if open}
    <!-- A non-modal dialog, not a menu: it holds pill toggles and a location picker,
         none of them menuitems, and `role="menu"` would put a screen reader into menu
         navigation where typing in the picker no longer reaches it.

         Desktop hangs it off the trigger at a fixed 20rem. A phone cannot: the trigger
         sits ~60px in from the edge, so 20rem ran ~20px past a 360px screen and gave the
         whole page a horizontal scroll. Below `sm` it therefore takes the width it is
         given instead, in one of two ways:
           • in the sticky header (`in-[header]`), `fixed` 0.5rem in from both screen
             edges and 4rem down — the header's `h-14` plus the same 0.5rem gap the
             desktop panel keeps below the 48px box. The search box itself is too narrow
             there (the brand and the menu flank it), the reasoning HeaderSearch's own
             suggestion panel spells out. `fixed` works only because the header draws no
             `backdrop-filter` (see TopBar).
           • in the homepage hero, which spans the screen, anchored to the search box
             (the root above goes `static`) and as wide as it. -->
    <div
      role="dialog"
      aria-label={variant === 'companies' ? 'Location' : 'Location and work format'}
      class="absolute left-0 top-[calc(100%+0.75rem)] z-50 max-h-[70vh] w-80 overflow-y-auto rounded-md border border-border bg-background p-4 shadow-lg max-sm:inset-x-0 max-sm:w-auto in-[header]:max-sm:fixed in-[header]:max-sm:inset-x-2 in-[header]:max-sm:top-16"
    >
      <div class="mb-3 flex items-center justify-between">
        <span class="text-sm font-semibold tracking-tight">
          {variant === 'companies' ? 'Location' : 'Location & format'}
        </span>
        {#if variant !== 'launcher'}
          <button
            type="button"
            onclick={clearAll}
            class="text-xs text-muted-foreground transition-colors hover:text-foreground"
          >
            Clear all
          </button>
        {/if}
      </div>

      {#if variant === 'jobs'}
        <div class="mb-4">
          <div class="mb-2 text-sm font-semibold tracking-tight">Work format</div>
          {@render storePills('work_mode', WORK_MODE_OPTIONS)}
        </div>
        <div class="border-t border-border pt-4">
          {#await import('./filters/LocationPane.svelte') then { default: LocationPane }}
            <LocationPane store={must(store, 'store')} {counts} />
          {:catch}
            <p role="alert" class="text-sm text-destructive">Location filters could not load.</p>
            <button
              type="button"
              class="mt-1 text-sm text-muted-foreground transition-colors hover:text-foreground"
              onclick={() => {
                open = false;
                trigger?.focus();
              }}
            >
              Close
            </button>
          {/await}
        </div>
      {:else if variant === 'companies'}
        <div class="mb-4">
          <div class="mb-2 text-sm font-semibold tracking-tight">Region</div>
          {@render storePills('regions', REGION_OPTIONS)}
        </div>
        <div>
          <div class="mb-2 text-sm font-semibold tracking-tight">Remote hiring</div>
          {@render storePills('remote_regions', REGION_OPTIONS)}
        </div>
      {:else}
        <div class="mb-4">
          <div class="mb-2 text-sm font-semibold tracking-tight">Work format</div>
          {@render navPills('work_mode', WORK_MODE_OPTIONS)}
        </div>
        <div>
          <div class="mb-2 text-sm font-semibold tracking-tight">Region</div>
          {@render navPills('regions', REGION_OPTIONS)}
        </div>
      {/if}
    </div>
  {/if}
</div>
