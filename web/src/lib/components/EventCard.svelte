<script lang="ts">
  import { resolve } from '$app/paths';
  import type { TechEvent } from '#lib/api.js';
  import { countryLabel } from '#lib/facets.js';
  import { locale } from '#lib/i18n/currentLocale.svelte.js';
  import {
    eventPlace,
    eventPrize,
    eventThemes,
    formatEventDates,
    kindLabel,
    sourceLabel,
    upcomingDeadline,
  } from '#lib/techEvents.js';
  import { Badge } from '#lib/ui/index.js';

  // One event in a list. The whole card links to the event's own page — the outbound
  // registration link lives there, so a list click never leaves the site.
  let { event }: { event: TechEvent } = $props();

  const MAX_THEMES = 3;

  const dates = $derived(formatEventDates(event.starts_at, event.ends_at, locale()));
  const deadline = $derived(upcomingDeadline(event, locale()));
  const prize = $derived(eventPrize(event));
</script>

<a
  href={resolve('/events/[slug]', { slug: event.slug })}
  class="flex flex-col gap-1.5 rounded-lg border border-border px-4 py-3 transition-colors hover:bg-accent"
>
  <div class="flex items-start justify-between gap-2">
    <span class="font-medium">{event.title}</span>
    <Badge variant="outline" class="shrink-0">{kindLabel(event.kind)}</Badge>
  </div>
  <p class="text-sm text-muted-foreground">
    <time datetime={event.starts_at}>{dates}</time> · {eventPlace(event, countryLabel)}
  </p>
  {#if deadline}
    <p class="text-sm font-medium text-foreground">{deadline}</p>
  {/if}
  <div class="flex flex-wrap items-center gap-1.5 text-xs text-muted-foreground">
    {#if prize}<Badge variant="brand">Prize {prize}</Badge>{/if}
    {#each eventThemes(event).slice(0, MAX_THEMES) as theme (theme)}
      <Badge variant="secondary">{theme}</Badge>
    {/each}
    <span class="ml-auto">
      {#if event.organizer}
        {event.organizer} ·
      {/if}via {sourceLabel(event.source)}
    </span>
  </div>
</a>
