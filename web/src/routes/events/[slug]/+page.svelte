<script lang="ts">
  import { ArrowRight, CalendarDays, MapPin, Trophy, Users } from '@lucide/svelte';
  import { page } from '$app/state';
  import Seo from '#lib/components/Seo.svelte';
  import { countryLabel } from '#lib/facets.js';
  import { locale } from '#lib/i18n/currentLocale.svelte.js';
  import { breadcrumbJsonLd, jsonLdScript, metaDescription } from '#lib/seo.js';
  import {
    EVENT_LANDINGS,
    eventJsonLd,
    eventPlace,
    eventPrize,
    formatEventDates,
    formatEventDay,
    kindLabel,
    sourceLabel,
    upcomingDeadline,
  } from '#lib/techEvents.js';
  import { Alert, Badge, Breadcrumbs, Button } from '#lib/ui/index.js';
  import type { PageData } from './$types';

  let { data }: { data: PageData } = $props();

  const event = $derived(data.event);
  const origin = $derived(page.url.origin);
  const canonical = $derived(`${origin}/events/${event.slug}`);
  const closed = $derived(event.closed_at !== null);
  const dates = $derived(formatEventDates(event.starts_at, event.ends_at, locale()));
  const place = $derived(eventPlace(event, countryLabel));
  const prize = $derived(eventPrize(event));
  const deadline = $derived(closed ? null : upcomingDeadline(event, locale()));
  const kind = $derived(kindLabel(event.kind));
  const cfpOpen = $derived(!!event.cfp_ends_at && new Date(event.cfp_ends_at).getTime() > Date.now());

  const title = $derived(`${event.title} — ${kind}, ${dates} · freehire`);
  // The source's own summary when there is one; otherwise the facts a searcher scans
  // for, so the snippet is never empty.
  const description = $derived(
    event.summary
      ? metaDescription(event.summary)
      : metaDescription(
          [
            `${kind} · ${dates} · ${place}.`,
            event.organizer ? `Organized by ${event.organizer}.` : '',
            prize ? `Prize: ${prize}.` : '',
            `Details and registration via ${sourceLabel(event.source)}.`,
          ]
            .filter(Boolean)
            .join(' '),
        ),
  );

  // The landing for this kind, when it has one, is the breadcrumb's middle step.
  const landing = $derived(EVENT_LANDINGS.find((l) => l.kind === event.kind));
  const breadcrumbItems = $derived([
    { name: 'Events', href: '/events' },
    ...(landing ? [{ name: landing.label, href: landing.path }] : []),
    { name: event.title },
  ]);
  // An ended event is not announced to search as a scheduled one: it keeps its page
  // for the links that reach it, but drops out of the index and its Event markup.
  const jsonLd = $derived(
    jsonLdScript([
      ...(closed ? [] : [eventJsonLd(event)]),
      breadcrumbJsonLd(
        breadcrumbItems.map((item) => ({ name: item.name, url: item.href ? `${origin}${item.href}` : canonical })),
      ),
    ]),
  );
</script>

<!-- No `image`: the event's own picture is an arbitrary size and format, while Seo
     declares a 1200×630 PNG, so the site's card stands in. It still reaches search
     through the Event markup. -->
<Seo {title} {description} {canonical} robots={closed ? 'noindex, follow' : undefined} />

<svelte:head>
  <!-- eslint-disable-next-line svelte/no-at-html-tags -- non-executable JSON-LD built by jsonLdScript, which escapes `<`; raw injection is the only way to emit a structured-data <script> -->
  {@html jsonLd}
</svelte:head>

<div class="mx-auto w-full max-w-3xl px-4 py-6">
  <Breadcrumbs items={breadcrumbItems} class="mb-4" />

  {#if closed}
    <!-- Closed covers an ended event and one its source stopped listing, which may still
         be ahead: the wording holds for both. -->
    <Alert class="mb-4">This listing is closed. Check the event page for current details.</Alert>
  {/if}

  <div class="flex flex-wrap items-center gap-2">
    <Badge variant="outline">{kind}</Badge>
    {#each event.themes as theme (theme)}
      <Badge variant="secondary">{theme}</Badge>
    {/each}
  </div>
  <h1 class="mt-2 text-2xl font-bold tracking-tight">{event.title}</h1>
  {#if event.organizer}
    <p class="mt-1 text-sm text-muted-foreground">by {event.organizer}</p>
  {/if}

  <dl class="mt-5 grid gap-3 text-sm sm:grid-cols-2">
    <div class="flex items-start gap-2">
      <CalendarDays class="mt-0.5 size-4 shrink-0 text-muted-foreground" aria-hidden="true" />
      <div>
        <dt class="sr-only">Dates</dt>
        <dd><time datetime={event.starts_at}>{dates}</time></dd>
      </div>
    </div>
    <div class="flex items-start gap-2">
      <MapPin class="mt-0.5 size-4 shrink-0 text-muted-foreground" aria-hidden="true" />
      <div>
        <dt class="sr-only">Where</dt>
        <dd>
          {place}{#if event.location && event.format !== 'online' && !place.includes(event.location)}<br /><span
              class="text-muted-foreground">{event.location}</span
            >{/if}
        </dd>
      </div>
    </div>
    {#if prize}
      <div class="flex items-start gap-2">
        <Trophy class="mt-0.5 size-4 shrink-0 text-muted-foreground" aria-hidden="true" />
        <div>
          <dt class="sr-only">Prize</dt>
          <dd>Prize {prize}</dd>
        </div>
      </div>
    {/if}
    {#if event.participants}
      <div class="flex items-start gap-2">
        <Users class="mt-0.5 size-4 shrink-0 text-muted-foreground" aria-hidden="true" />
        <div>
          <dt class="sr-only">Participants</dt>
          <dd>{event.participants.toLocaleString('en-US')} registered</dd>
        </div>
      </div>
    {/if}
  </dl>

  {#if event.summary}
    <p class="mt-5 text-base leading-relaxed">{event.summary}</p>
  {/if}

  {#if !closed}
    <div class="mt-6 flex flex-wrap items-center gap-3">
      <!-- nofollow, like a job's apply link: the destination is the organizer's own
           site, which the catalogue never vetted. -->
      <Button variant="cta" size="lg" href={event.url} target="_blank" rel="nofollow noopener noreferrer">
        {event.kind === 'conference' ? 'Visit event' : 'Register'}
        <ArrowRight class="size-4" />
      </Button>
      {#if deadline}<span class="text-sm font-medium">{deadline}</span>{/if}
    </div>
  {:else}
    <p class="mt-6 text-sm">
      <!-- eslint-disable-next-line svelte/no-navigation-without-resolve -- external: the organizer's own event page -->
      <a href={event.url} target="_blank" rel="nofollow noopener noreferrer" class="underline">Event page</a>
    </p>
  {/if}

  {#if event.cfp_url || event.cfp_ends_at}
    <section class="mt-6 rounded-lg border border-border p-4">
      <h2 class="text-base font-semibold">Call for papers</h2>
      <p class="mt-1 text-sm text-muted-foreground">
        {#if event.cfp_ends_at}
          {cfpOpen ? 'Closes' : 'Closed'}
          <time datetime={event.cfp_ends_at}>{formatEventDay(event.cfp_ends_at, locale())}</time>.
        {:else if closed}
          Check the event page for the call for papers.
        {:else}
          Talk submissions are open.
        {/if}
      </p>
      {#if event.cfp_url && !closed && (!event.cfp_ends_at || cfpOpen)}
        <Button href={event.cfp_url} target="_blank" rel="nofollow noopener noreferrer" size="sm" class="mt-3">
          Submit a talk
        </Button>
      {/if}
    </section>
  {/if}

  <p class="mt-8 text-xs text-muted-foreground">
    Listed via {sourceLabel(event.source)}. Dates and details come from the organizer's listing; check the event page
    before you plan around them.
  </p>
</div>
