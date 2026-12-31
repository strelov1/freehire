<script lang="ts">
  import { goto } from '$app/navigation';
  import { resolve } from '$app/paths';
  import { ArrowRight } from '@lucide/svelte';
  import HeaderSearch from './HeaderSearch.svelte';
  import GlitchWord from './GlitchWord.svelte';
  import RecentJobsFeed from './RecentJobsFeed.svelte';
  import { ROLE_PLACEHOLDER } from '#lib/placeholderRoles.js';
  import { api } from '#lib/api.js';
  import { browseQuery, planForSuggestion } from '#lib/browseTarget.js';
  import type { ApplyPlan } from '#lib/apiSuggestions.js';
  import { countryLabel } from '#lib/locationOptions.js';
  import { emptyFilters, filtersToParams } from '#lib/facetModel.js';
  import type { StagedFilters } from '#lib/stagedFilters.svelte.js';
  import { EXTENSION_FIREFOX_URL, EXTENSION_STORE_URL } from '#lib/extensionLinks.js';
  import ExtensionPanelPreview from './ExtensionPanelPreview.svelte';
  import { starterSuggestions } from '#lib/suggestions.js';
  import { Button, ProviderIcon, SectionLabel } from '#lib/ui/index.js';
  import McpSetup from './McpSetup.svelte';
  import ChatExample from './ChatExample.svelte';
  import type { CatalogScale, FacetCounts } from '#lib/types.js';
  import { formatCount } from '#lib/utils.js';

  // The homepage. One search box on an otherwise empty screen, and under it — for the
  // visitor who came to look rather than to search — how big the catalogue is and the
  // two places freehire runs that are not this page.
  //
  // The box is the header's own search component at hero size. On a page with no list
  // registered, that component already drives a target that turns every pick into a
  // link to the feed (see browseTarget) — so the dropdown, its three sections, the
  // keyboard walk, the composed picks and the hotkeys all arrive here unchanged, and
  // the landing owns none of that behaviour. The header renders no box on this route
  // (see TopBar): one screen, one field.
  //
  // Everything below the fold is a POINTER, not a second copy of a page that exists:
  // /open owns the numbers, /cli owns the CLI, /features/extension owns the extension.
  // Each section here says the one sentence that makes someone click, and the copy is
  // lifted verbatim from the page it leads to rather than written again.
  let {
    counts,
    scale,
  }: {
    /** The unfiltered category and country distributions, or null when the call
     *  failed. Feeds both rows of chips below and — handed to the box — the empty
     *  dropdown's starting points, so the two cannot disagree about what the catalogue
     *  holds. */
    counts: FacetCounts | null;
    /** How big the catalogue is, or null when the call failed. */
    scale: CatalogScale | null;
  } = $props();

  /** How many shortcuts each row draws. The dropdown offers ten crafts; six and three
   *  are what fit on ONE line each at 1280px, measured rather than guessed — every chip
   *  carries a six-digit count, so eight of them wrapped to three lines and pushed the
   *  catalogue's own figures off the first screen. Those figures are the argument this
   *  page makes; the shortcuts are a convenience, so the shortcuts give way. */
  const CHIP_LIMIT = 6;
  const COUNTRY_CHIP_LIMIT = 3;

  /** The headline's swapping word: "tech" first (it is what the server renders and what
   *  a screen reader hears), then other specializations the catalogue carries. Short
   *  ones only, so "Every … job," still fits one line on a phone. */
  const HERO_WORDS = ['tech', 'legal', 'marketing', 'sales', 'design', 'finance', 'data', 'product', 'HR'];

  type Chip = { href: string; label: string; count?: number };

  /** Where a chip goes, serialized by the same `browseQuery` a pick in the dropdown
   *  navigates through — so the link and the control that offers it cannot come to
   *  filter differently. A chip always names exactly one facet, so the query is never
   *  empty and needs no fallback to the bare feed.
   *
   *  Rendered as a real `<a href>` rather than a click handler: these are the
   *  homepage's only outgoing links into the catalogue, so they are what a crawler
   *  follows to reach the feed at all. */
  function planHref(plan: ApplyPlan): string {
    return `${resolve('/jobs')}?${browseQuery(plan)}`;
  }

  function feedHref(param: string, value: string): string {
    return planHref({ facets: [[param, value]] });
  }

  /** What, rather than where: the starting points in the curated group order the filter
   *  modal uses — Engineering first, the consumer industries last. Built by the same
   *  function the dropdown's empty state uses, from the same distribution, and turned
   *  into a link by the same `planForSuggestion` the dropdown applies — so which facet
   *  a craft means is answered in one place, not two. */
  const crafts = $derived<Chip[]>(
    starterSuggestions(counts, CHIP_LIMIT)
      .map((s) => ({
        href: planHref(planForSuggestion(s)),
        label: s.label,
        count: s.count,
      }))
      // Biggest first, as the row's own label promises.
      .sort((a, b) => (b.count ?? 0) - (a.count ?? 0)),
  );

  /** Where, rather than what. Remote leads because it is the answer that is not a place;
   *  behind it the busiest countries the catalogue actually carries — measured, not
   *  listed, so this row cannot offer a country with nothing in it.
   *
   *  Unlike the crafts there is no curated order to honour: a country's only claim on
   *  the row is how much work is in it. */
  const places = $derived<Chip[]>([
    { href: feedHref('work_mode', 'remote'), label: 'Remote' },
    ...Object.entries(counts?.facets?.countries ?? {})
      .sort(([, a], [, b]) => b - a)
      .slice(0, COUNTRY_CHIP_LIMIT)
      .map(([code, count]) => ({
        href: feedHref('countries', code),
        label: countryLabel(code),
        count,
      })),
  ]);

  type Figure = { value: string; label: string };

  /** One catalogue figure, or nothing at all. A cold stats snapshot answers with an
   *  estimated open-job count and zeroes the figures that exist only in the database,
   *  so a zero here is an ABSENT measurement — and a homepage that says "0 companies"
   *  is worse than one that says nothing. Same rule /open applies to the same
   *  snapshot. */
  function figure(value: number | undefined, label: string): Figure | null {
    if (!value) return null;
    return { value: value.toLocaleString('en-US'), label };
  }

  /** The hero's one number, live from the same snapshot as the figures below and
   *  floored to a tenth of a million (4,968,000 → "4.9M+", never "5M+"): a "+" figure
   *  must not overstate the catalogue. The fallback is the last measured floor. */
  const jobsFigure = $derived(
    scale?.unique_open_jobs ? `${formatCount(Math.floor(scale.unique_open_jobs / 1e5) * 1e5)}+` : '8.2M+',
  );

  const figures = $derived(
    [
      // The de-duplicated count, the one /jobs shows — `open_jobs` counts a posting
      // once per board carrying it, so it overstates the catalogue a click below opens.
      figure(scale?.unique_open_jobs, 'unique jobs'),
      figure(scale?.companies, 'companies'),
      figure(scale?.sources, 'sources'),
      figure(scale?.ats_platforms, 'ATS platforms'),
    ].filter((f) => f !== null),
  );

  /** The All-filters modal, hosted here rather than by a list — there is no list.
   *
   *  Everywhere else this modal NARROWS what is already on screen, so it writes into
   *  that page's URL-synced store as you pick. Here it COMPOSES a search: it is seeded
   *  empty, edits nothing, and its footer hands back the staged selection, which
   *  becomes the query the feed opens with. `seed` and `onApply` are the modal's own
   *  provisions for exactly this — the same pair the profile editor uses. */
  let filtersOpen = $state(false);

  /** The distribution behind the modal's controls, recomputed as the selection moves.
   *
   *  Not optional decoration: a DYNAMIC facet — Skills, City, Job language, Source —
   *  has no compiled option list at all. FacetSection builds its entire list from this
   *  map (see its `def.dynamic` branch), so without it those four panes are empty
   *  selects with nothing to pick. The page's own `counts` cannot serve: the SSR call
   *  asks for `category` and `countries` alone, which is all the chips need.
   *
   *  `disjunctive` so each facet's numbers ignore its own selection — the same call
   *  every other host of this modal makes. */
  const stagedCounts = (params: URLSearchParams) => api.facetCounts(params, { disjunctive: true });

  /** How many postings the staged selection would open, for the footer's Apply — read
   *  off the same count call rather than a one-row search, the way /analytics does. */
  const previewCount = (params: URLSearchParams) => api.facetCounts(params).then((c) => c.total);

  function searchWithFilters(staged: StagedFilters) {
    filtersOpen = false;
    const query = filtersToParams(staged.value).toString();
    // eslint-disable-next-line svelte/no-navigation-without-resolve -- query appended to a resolved path
    void goto(query ? `${resolve('/jobs')}?${query}` : resolve('/jobs'));
  }
</script>

<!-- One row of shortcuts into the catalogue. Two rows use it — the crafts and the
     places — and they differ only in what they list, so they are one shape. -->
{#snippet chipRow(label: string, chips: Chip[])}
  <div class="flex flex-col items-center gap-2">
    <p class="text-xs text-muted-foreground" aria-hidden="true">{label}</p>
    <nav aria-label={label} class="flex flex-wrap justify-center gap-2">
      {#each chips as chip (chip.href)}
        <!-- eslint-disable svelte/no-navigation-without-resolve -- feedHref resolves /jobs and appends the serialized filter -->
        <a
          href={chip.href}
          class="rounded-full border border-border px-3 py-1.5 text-sm text-muted-foreground transition-colors hover:border-brand-strong hover:text-foreground"
        >
          {chip.label}
          {#if chip.count !== undefined}
            <span class="ml-1 text-xs tabular-nums">{chip.count.toLocaleString('en-US')}</span>
          {/if}
        </a><!-- eslint-enable svelte/no-navigation-without-resolve -->
      {/each}
    </nav>
  </div>
{/snippet}

<!-- The one link shape this page uses twice: an onward link with an arrow that leans
     when you point at it. Written once so the two cannot drift into being two
     different-looking ways of saying "there is more of this over there". -->
{#snippet onward(href: string, text: string)}
  <!-- eslint-disable svelte/no-navigation-without-resolve -- every caller passes a resolve() result; the rule cannot see through a snippet parameter -->
  <a
    {href}
    class="group inline-flex items-center gap-1.5 text-sm font-medium text-foreground underline decoration-border underline-offset-4 transition-colors hover:decoration-foreground"
  >
    {text}
    <ArrowRight class="size-4 transition-transform group-hover:translate-x-0.5" />
  </a><!-- eslint-enable svelte/no-navigation-without-resolve -->
{/snippet}

<!-- Hero. Deliberately shorter than the viewport: `-19rem` is the 3.5rem header plus
     the room the figures below need, so how big the catalogue is lands on the FIRST
     screen rather than under it. The number is the argument — a stranger deciding
     whether to type anything into the box is answering "does this place even have my
     job", and making them scroll to find out asks them to trust it first.

     `svh` rather than `vh`: on mobile Safari `100vh` counts browser chrome that is not
     there, so the box it centres would sit noticeably below the middle of the screen.

     `dot-grid` is the shared backdrop from app.css that every landing hero here wears.
     `dot-grid-centred` (also in app.css) is its one variant: the same grid, the same
     fade from the top, moved to the horizontal centre because this hero is not a left
     column beside a visual. -->
<section
  class="dot-grid dot-grid-centred -mx-4 flex min-h-[calc(100svh-19rem)] flex-col items-center justify-center px-4 pb-10 pt-10"
>
  <div class="flex w-full max-w-2xl flex-col items-center gap-6">
    <!-- No mark or wordmark here: the header carries both, three centimetres above and
         on the same screen. Repeating them made the page introduce itself twice before
         it said anything. -->
    <div class="flex flex-col items-center gap-5 text-center">
      <h1 class="text-balance text-3xl font-semibold tracking-tight sm:text-4xl">
        <!-- A hard break after the comma: the swapping word changes width, and without it
             the line would rewrap — and the whole heading jump — on every swap. -->
        Every <GlitchWord words={HERO_WORDS} /> job,<br />straight from the source.
      </h1>
      <!-- The developer doors live in this one sentence rather than in a row of buttons
           under the box: the box stays the page's only task, and the hero stays two lines. -->
      <p class="text-balance text-base leading-relaxed text-muted-foreground">
        {jobsFigure} live postings. Search them here, on
        <a
          href={resolve('/app')}
          class="whitespace-nowrap font-medium text-foreground underline decoration-border underline-offset-4 hover:decoration-foreground"
        >
          your iPhone
        </a>, from
        <a
          href={resolve('/agents')}
          class="whitespace-nowrap font-medium text-foreground underline decoration-border underline-offset-4 hover:decoration-foreground"
        >
          your AI agent
        </a>, or through
        <a
          href={resolve('/jobs-api')}
          class="whitespace-nowrap font-medium text-foreground underline decoration-border underline-offset-4 hover:decoration-foreground"
        >
          the API
        </a>. Free and open source.
      </p>
    </div>

    <!-- The box's root is `min-w-0 flex-1`, so this wrapper is what sets its width.
         `relative z-30` makes it the layer every panel the box opens (suggestions, the
         Location popover, the link panel — each `z-50` inside it) is drawn in: above
         the chips and figures that follow it in the page, and below the sticky header
         (`z-40`), so a panel left open while the page scrolls slides under the header
         instead of over it. -->
    <div class="relative z-30 flex w-full">
      <!-- The visible examples are roles; the accessible name is the broad one, because
           this box does search companies and skills too. An example is a starting point
           rather than a boundary, and a role is what people actually type first.

           `autofocus` stays, deliberately: this box is the page's one task, it takes the
           caret only at `sm` and up (HeaderSearch's WIDE_QUERY), and it opens no panel
           when it does. What a screen-reader user loses is the h1 and one sentence, and
           both precede the box in the DOM, so reading backwards from the field reaches
           them; the field announces itself by the descriptive name below rather than by
           an example role. -->
      <HeaderSearch
        placeholder={ROLE_PLACEHOLDER}
        label="Search jobs, companies and skills"
        size="hero"
        autofocus
        {counts}
        onOpenFilters={() => (filtersOpen = true)}
      />
    </div>

    {#if crafts.length > 0}
      {@render chipRow('Biggest specializations', crafts)}
    {/if}
    {#if places.length > 1}
      <!-- Only with real countries behind it: Remote alone is a row that looks like a
           measurement and is a constant. -->
      {@render chipRow('Locations', places)}
    {/if}

    {@render onward(resolve('/jobs'), 'See every specialization and location in the catalogue')}
  </div>
</section>

{#if figures.length > 0}
  <!-- How big it is. The figures come from the one catalogue-scale snapshot /open
       reads, so the two pages cannot quote numbers measured at different moments —
       and a figure the snapshot could not measure is dropped rather than shown as a
       zero. `tabular-nums` keeps the row from twitching as the counts move. -->
  <section class="border-t border-border py-10">
    <SectionLabel as="h2" text="The catalogue, today" />
    <dl class="mt-6 grid grid-cols-2 gap-x-6 gap-y-6 sm:grid-cols-4">
      {#each figures as f (f.label)}
        <!-- `flex-col-reverse` so the number reads first and the label sits under it,
             while the DOM keeps the term before its description. The label is written
             once and is its own <dt>: an sr-only copy plus an aria-label plus a visible
             span was three spellings of one word, and each could go stale alone. -->
        <div class="flex flex-col-reverse gap-1">
          <dt class="text-sm text-muted-foreground">{f.label}</dt>
          <dd class="text-3xl font-semibold tabular-nums tracking-tight sm:text-4xl">
            {f.value}
          </dd>
        </div>
      {/each}
    </dl>
    <div class="mt-6">
      {@render onward(resolve('/open'), 'Every number, live, with the endpoint behind it')}
    </div>
  </section>
{/if}

<!-- The two places freehire runs that are not a web page. Side by side because they
     are the same offer twice — the catalogue where you already work — and stacking
     them would make the second read as an afterthought. Each card carries its own
     evidence: the CLI its install line, the extension what the panel actually does. -->
<section class="border-t border-border py-12 sm:py-16">
  <SectionLabel as="h2" text="For your agent and your browser" />
  <!-- `grid-cols-1` is load-bearing, not the default written out: with no column template
       the single track below `lg` is `auto`, which sizes to its widest content — the
       install line in the `pre`, which does not wrap. That took the track to 416px on a
       390px phone and gave the whole page a horizontal scrollbar. Tailwind's `grid-cols-*`
       are `repeat(N, minmax(0, 1fr))` for exactly this, and the `pre` scrolls itself. -->
  <div class="mt-8 grid grid-cols-1 gap-6 lg:grid-cols-2">
    <div class="flex flex-col gap-5 rounded-xl border border-border p-6 sm:p-8">
      <h3 class="text-2xl font-semibold tracking-tight">Search and track from your AI assistant.</h3>
      <p class="text-sm leading-relaxed text-muted-foreground">
        Add freehire to your assistant and ask for jobs in plain words.
      </p>
      <div class="[zoom:0.8]"><ChatExample /></div>
      <McpSetup iconsOnly />

      <div class="mt-auto flex flex-wrap items-center justify-end gap-3">
        <Button href={resolve('/mcp')} variant="cta" size="md" class="group">
          Connect your assistant
          <ArrowRight class="size-4 transition-transform group-hover:translate-x-1" />
        </Button>
        <Button href={resolve('/cli')} variant="ghost" size="md">CLI docs</Button>
      </div>
    </div>

    <div class="flex flex-col gap-5 rounded-xl border border-border p-6 sm:p-8">
      <div class="flex flex-col gap-3">
        <h3 class="text-2xl font-semibold tracking-tight">Apply where you already are.</h3>
        <p class="text-sm leading-relaxed text-muted-foreground">
          A job-application agent in Chrome's side panel, next to the posting you are reading — on any site, not just
          the ones freehire tracks.
        </p>
      </div>

      <!-- The same preview as /features/extension, drawn smaller: `zoom` shrinks the layout box too, unlike a transform. -->
      <!-- Centred in whatever height the taller card beside it leaves, so the spare room
           sits around the preview instead of as one empty band above the buttons. -->
      <div class="flex flex-1 items-center">
        <div class="w-full [zoom:0.7]"><ExtensionPanelPreview /></div>
      </div>

      <div class="mt-auto flex flex-wrap items-center justify-end gap-3">
        <Button href={EXTENSION_STORE_URL} target="_blank" variant="primary" size="md">
          <ProviderIcon provider="chrome" class="size-4" />
          Add to Chrome
        </Button>
        <Button href={EXTENSION_FIREFOX_URL} target="_blank" variant="outline" size="md">
          <ProviderIcon provider="firefox" class="size-4" />
          Add to Firefox
        </Button>
      </div>
    </div>
  </div>
</section>

<RecentJobsFeed />

<!-- Seeded empty and applied by navigating: see `searchWithFilters`. `savedSearches`
     is off — that tab manages the alerts a signed-in visitor saved from a list, and
     this modal has no list behind it. `counts` seeds the controls before the first
     staged fetch answers; `stagedCounts` is what keeps them right, and what gives the
     dynamic facets any options at all. -->
{#if filtersOpen}
  {#await import('./filters/FilterModal.svelte') then { default: FilterModal }}
    <FilterModal
      seed={emptyFilters()}
      {counts}
      {stagedCounts}
      {previewCount}
      open={filtersOpen}
      onClose={() => (filtersOpen = false)}
      applyLabel="Search jobs"
      onApply={searchWithFilters}
    />
  {:catch}
    <div class="fixed inset-x-4 bottom-4 z-50 rounded-lg border border-border bg-background p-4 shadow-lg">
      <p role="alert">Filters could not load.</p>
      <button
        type="button"
        class="mt-1 text-sm text-muted-foreground transition-colors hover:text-foreground"
        onclick={() => (filtersOpen = false)}
      >
        Close
      </button>
    </div>
  {/await}
{/if}
