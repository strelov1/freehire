// The tech-events section (/events): its vocabulary, the URL filter model, and the
// formatting and structured data the list and detail pages share. Pure and `$app`-free,
// so all of it is unit-tested without a DOM.

import type { TechEvent } from './api-types';
import type { Locale } from './i18n/locale';

export const EVENT_KINDS = ['hackathon', 'conference', 'ctf', 'contest', 'competition'] as const;
export const EVENT_FORMATS = ['online', 'in_person', 'hybrid'] as const;

export type EventKind = (typeof EVENT_KINDS)[number];
export type EventSort = 'start' | 'deadline';

const KIND_LABELS: Record<string, string> = {
  hackathon: 'Hackathon',
  conference: 'Conference',
  ctf: 'CTF',
  contest: 'Contest',
  competition: 'Competition',
};

const FORMAT_LABELS: Record<string, string> = {
  online: 'Online',
  in_person: 'In person',
  hybrid: 'Hybrid',
};

const SOURCE_LABELS: Record<string, string> = {
  devpost: 'Devpost',
  mlh: 'MLH',
  devfolio: 'Devfolio',
  confstech: 'confs.tech',
  'developers-events': 'developers.events',
  ctftime: 'CTFtime',
  codeforces: 'Codeforces',
};

// The server sends open vocabularies as strings, so an unknown value still renders as
// itself rather than as a blank — a new source or kind shows up readable before this
// file learns its name.
export const kindLabel = (kind: string): string => KIND_LABELS[kind] ?? kind;
export const formatLabel = (format: string): string => FORMAT_LABELS[format] ?? format;
export const sourceLabel = (source: string): string => SOURCE_LABELS[source] ?? source;

/** The kind landing pages: one indexable page per kind people search for by name.
 *  Static routes under /events, so SvelteKit prefers them over `/events/[slug]`.
 *  `competition` has none — nobody searches for "tech competitions" as a category. */
export const EVENT_LANDINGS = [
  {
    path: '/events/hackathons',
    label: 'Hackathons',
    kind: 'hackathon',
    heading: 'Upcoming hackathons',
    title: 'Upcoming hackathons — online and in person · freehire',
    description:
      'Upcoming hackathons, online and in person, with dates, prizes and registration deadlines — gathered from Devpost, MLH, Devfolio and more.',
  },
  {
    path: '/events/conferences',
    label: 'Conferences',
    kind: 'conference',
    heading: 'Upcoming tech conferences',
    title: 'Upcoming tech conferences and open CFPs · freehire',
    description: 'Upcoming developer and tech conferences worldwide, with dates, venues and open calls for papers.',
  },
  {
    path: '/events/ctf',
    label: 'CTF',
    kind: 'ctf',
    heading: 'Upcoming CTF competitions',
    title: 'Upcoming CTF competitions · freehire',
    description:
      'Upcoming capture-the-flag security competitions, online and on site, with dates and formats from CTFtime.',
  },
  {
    path: '/events/contests',
    label: 'Contests',
    kind: 'contest',
    heading: 'Upcoming programming contests',
    title: 'Upcoming programming contests · freehire',
    description: 'Upcoming competitive programming contests with start times and registration deadlines.',
  },
] as const satisfies readonly {
  path: string;
  label: string;
  kind: EventKind;
  heading: string;
  title: string;
  description: string;
}[];

export type EventLanding = (typeof EVENT_LANDINGS)[number];

/** The landing served at `path`. Typed on the known paths, so a route naming one that
 *  does not exist fails to compile rather than at render. */
export function eventLanding(path: EventLanding['path']): EventLanding {
  const landing = EVENT_LANDINGS.find((l) => l.path === path);
  if (!landing) throw new Error(`no event landing at ${path}`);
  return landing;
}

/** The filters a list URL carries. Facets are arrays because the API ORs repeated
 *  values; the page's own controls set at most one of each. */
export interface EventFilters {
  q: string;
  kind: string[];
  format: string[];
  country: string[];
  openCfp: boolean;
  sort: EventSort;
}

/** Every value a facet param holds, repeated or comma-joined, deduplicated in order. */
function facetValues(params: URLSearchParams, key: string, valid: (v: string) => boolean): string[] {
  const out: string[] = [];
  for (const raw of params.getAll(key)) {
    for (const part of raw.split(',')) {
      const value = part.trim().toLowerCase();
      if (value && valid(value) && !out.includes(value)) out.push(value);
    }
  }
  return out;
}

const isKind = (v: string) => (EVENT_KINDS as readonly string[]).includes(v);
const isFormat = (v: string) => (EVENT_FORMATS as readonly string[]).includes(v);
const isCountry = (v: string) => /^[a-z]{2}$/.test(v);

/** Read the filters from a list URL. Anything unknown is dropped rather than passed
 *  on: these URLs are hand-edited and crawled, and a junk value must neither reach
 *  the API nor mint a distinct canonical. */
export function eventFiltersFromParams(params: URLSearchParams): EventFilters {
  const sort = params.get('sort');
  return {
    q: (params.get('q') ?? '').trim(),
    kind: facetValues(params, 'kind', isKind),
    format: facetValues(params, 'format', isFormat),
    country: facetValues(params, 'country', isCountry),
    openCfp: params.get('open_cfp') === 'true',
    sort: sort === 'deadline' ? 'deadline' : 'start',
  };
}

/** The filters as query params, in one fixed order, defaults omitted — so the same
 *  view always has the same address. `omitKind` is for a kind landing, whose path
 *  already names the kind. */
export function eventFiltersToParams(filters: EventFilters, { omitKind = false } = {}): URLSearchParams {
  const params = new URLSearchParams();
  if (filters.q) params.set('q', filters.q);
  if (!omitKind) for (const kind of filters.kind) params.append('kind', kind);
  for (const format of filters.format) params.append('format', format);
  for (const country of filters.country) params.append('country', country);
  if (filters.openCfp) params.set('open_cfp', 'true');
  if (filters.sort !== 'start') params.set('sort', filters.sort);
  return params;
}

/** The list address for a filter set. A lone kind that has a landing goes in the path,
 *  so the view a visitor picks is the indexable page; any other set is /events with
 *  every kind in the query. */
export function eventListHref(filters: EventFilters): {
  path: '/events' | EventLanding['path'];
  params: URLSearchParams;
} {
  const landing = filters.kind.length === 1 ? EVENT_LANDINGS.find((l) => l.kind === filters.kind[0]) : undefined;
  return { path: landing?.path ?? '/events', params: eventFiltersToParams(filters, { omitKind: !!landing }) };
}

// Event times are instants, but what a reader wants is the calendar day the event is
// on. Formatting in UTC keeps the server render and the hydrated page on the same
// day whatever zone either runs in.
const DAY_PARTS = { year: 'numeric', month: 'short', day: 'numeric', timeZone: 'UTC' } as const;

/** "Jan 8 – 10, 2027" — the event's span in `locale`, collapsing what the two ends
 *  share. A missing or unparseable end (or one before the start) is a single day. */
export function formatEventDates(startsAt: string, endsAt: string | null, locale: Locale): string {
  const start = new Date(startsAt);
  if (Number.isNaN(start.getTime())) return '';
  const fmt = new Intl.DateTimeFormat(locale, DAY_PARTS);
  const end = endsAt ? new Date(endsAt) : null;
  if (!end || Number.isNaN(end.getTime()) || end <= start) return fmt.format(start);
  return fmt.formatRange(start, end);
}

/** A single instant as a date, in the same UTC calendar as `formatEventDates`. */
export function formatEventDay(at: string, locale: Locale): string {
  const d = new Date(at);
  return Number.isNaN(d.getTime()) ? '' : new Intl.DateTimeFormat(locale, DAY_PARTS).format(d);
}

const DAY_MS = 86_400_000;

/** The nearest deadline still ahead — registration first, then the call for papers —
 *  phrased for a card: "Registration closes in 3 days". Null when neither is ahead.
 *  Past `FAR_DAYS` the count stops helping and the date is shown instead. */
export function upcomingDeadline(event: TechEvent, locale: Locale, now: Date = new Date()): string | null {
  const candidates: [string, string | null][] = [
    ['Registration closes', event.registration_ends_at],
    ['CFP closes', event.cfp_ends_at],
  ];
  for (const [label, at] of candidates) {
    if (!at) continue;
    const ms = new Date(at).getTime() - now.getTime();
    if (Number.isNaN(ms) || ms <= 0) continue;
    return `${label} ${relativeDays(ms, at, locale)}`;
  }
  return null;
}

const FAR_DAYS = 60;

function relativeDays(ms: number, at: string, locale: Locale): string {
  const days = Math.ceil(ms / DAY_MS);
  if (ms < DAY_MS) return 'within a day';
  if (days > FAR_DAYS) return `on ${formatEventDay(at, locale)}`;
  return `in ${days} days`;
}

/** Where the event happens, for a card: "Online", or the city and country. */
export function eventPlace(event: TechEvent, countryName: (code: string) => string): string {
  const where = [event.city, event.country ? countryName(event.country) : undefined].filter(Boolean).join(', ');
  const venue = where || event.location || '';
  if (event.format === 'online') return formatLabel('online');
  return venue ? `${formatLabel(event.format)} · ${venue}` : formatLabel(event.format);
}

/** The prize as worth showing, or null. Sources word "no prize" as "$0", which is
 *  not a prize. */
export function eventPrize(event: TechEvent): string | null {
  const worded = event.prize?.trim();
  if (worded && !/^\D{0,3}0([.,]0+)?$/.test(worded)) return worded;
  if (event.prize_usd && event.prize_usd > 0) return `$${event.prize_usd.toLocaleString('en-US')}`;
  return null;
}

/** The event's themes, each once. The server drops repeats when it crawls, but an event
 *  that closed before it did still carries them, and a repeated key breaks the page. */
export const eventThemes = (event: TechEvent): string[] => [...new Set(event.themes)];

const ATTENDANCE: Record<string, string> = {
  online: 'https://schema.org/OnlineEventAttendanceMode',
  in_person: 'https://schema.org/OfflineEventAttendanceMode',
  hybrid: 'https://schema.org/MixedEventAttendanceMode',
};

/** schema.org Event for one event page. Location follows the attendance mode: a
 *  VirtualLocation online, a Place in person, both when hybrid. */
export function eventJsonLd(event: TechEvent): Record<string, unknown> {
  const virtual = { '@type': 'VirtualLocation', url: event.url };
  const address: Record<string, string> = { '@type': 'PostalAddress' };
  if (event.city) address.addressLocality = event.city;
  if (event.country) address.addressCountry = event.country.toUpperCase();
  const place: Record<string, unknown> = {
    '@type': 'Place',
    name: event.location || event.city || event.title,
    ...(event.city || event.country ? { address } : {}),
  };
  const location = event.format === 'online' ? virtual : event.format === 'hybrid' ? [place, virtual] : place;

  const ld: Record<string, unknown> = {
    '@context': 'https://schema.org',
    '@type': 'Event',
    name: event.title,
    startDate: event.starts_at,
    eventAttendanceMode: ATTENDANCE[event.format] ?? ATTENDANCE.online,
    eventStatus: 'https://schema.org/EventScheduled',
    location,
    url: event.url,
  };
  if (event.ends_at) ld.endDate = event.ends_at;
  if (event.summary) ld.description = event.summary;
  if (event.image_url) ld.image = event.image_url;
  if (event.organizer) ld.organizer = { '@type': 'Organization', name: event.organizer };
  return ld;
}

/** Canonical and robots for an event list page. A filtered view is canonical to itself
 *  (share sheets hand out the canonical) but kept out of the index; the bare list and
 *  each landing, and their numbered pages, are what gets indexed. Mirrors jobsFeedSeo. */
export function eventListSeo(
  origin: string,
  pathname: string,
  filters: EventFilters,
  pageNumber: number,
  { landing = false, total }: { landing?: boolean; total?: number } = {},
): { canonical: string; robots?: string } {
  const params = eventFiltersToParams(filters, { omitKind: landing });
  const filtered = params.size > 0;
  if (pageNumber > 1) params.set('page', String(pageNumber));
  const qs = params.toString();
  return {
    canonical: `${origin}${pathname}${qs ? `?${qs}` : ''}`,
    robots: filtered || total === 0 ? 'noindex, follow' : undefined,
  };
}
