import { describe, expect, it } from 'vitest';

import type { TechEvent } from './api-types';
import {
  EVENT_LANDINGS,
  eventFiltersFromParams,
  eventFiltersToParams,
  eventJsonLd,
  eventLanding,
  eventListSeo,
  eventPlace,
  eventPrize,
  formatEventDates as formatRange,
  upcomingDeadline,
} from './techEvents';

function event(overrides: Partial<TechEvent> = {}): TechEvent {
  return {
    slug: 'hack-canada-2027-1a2b3c4d',
    kind: 'hackathon',
    title: 'Hack Canada 2027',
    url: 'https://hackcanada.org',
    source: 'mlh',
    starts_at: '2027-01-08T22:00:00Z',
    ends_at: '2027-01-10T22:00:00Z',
    format: 'in_person',
    location: 'Toronto, Ontario',
    city: 'Toronto',
    country: 'ca',
    registration_ends_at: null,
    cfp_ends_at: null,
    prize_usd: null,
    themes: ['Hardware'],
    participants: null,
    closed_at: null,
    ...overrides,
  };
}

const countryName = (code: string) => ({ ca: 'Canada', de: 'Germany' })[code] ?? code;

describe('eventFiltersFromParams', () => {
  it('reads repeated and comma-joined facets, lowercased and deduplicated', () => {
    const f = eventFiltersFromParams(new URLSearchParams('kind=hackathon,CTF&kind=ctf&country=de&country=ca,de'));
    expect(f.kind).toEqual(['hackathon', 'ctf']);
    expect(f.country).toEqual(['de', 'ca']);
  });

  // These URLs are crawled and hand-edited: a junk value must not reach the API or
  // mint a canonical of its own.
  it('drops values outside the vocabulary', () => {
    const f = eventFiltersFromParams(new URLSearchParams('kind=meetup&format=vr&country=deu&sort=random&open_cfp=1'));
    expect(f).toEqual({ q: '', kind: [], format: [], country: [], openCfp: false, sort: 'start' });
  });

  it('round-trips through eventFiltersToParams in a fixed order', () => {
    const raw = new URLSearchParams('sort=deadline&open_cfp=true&country=de&format=online&kind=conference&q=%20ai%20');
    expect(eventFiltersToParams(eventFiltersFromParams(raw)).toString()).toBe(
      'q=ai&kind=conference&format=online&country=de&open_cfp=true&sort=deadline',
    );
  });

  it('leaves the kind to the path on a landing', () => {
    const f = eventFiltersFromParams(new URLSearchParams('kind=ctf&format=online'));
    expect(eventFiltersToParams(f, { omitKind: true }).toString()).toBe('format=online');
  });
});

describe('eventListSeo', () => {
  const bare = eventFiltersFromParams(new URLSearchParams());

  it('indexes the bare list and its numbered pages, each canonical to itself', () => {
    expect(eventListSeo('https://x.test', '/events', bare, 1, { total: 5 })).toEqual({
      canonical: 'https://x.test/events',
      robots: undefined,
    });
    expect(eventListSeo('https://x.test', '/events', bare, 3, { total: 100 }).canonical).toBe(
      'https://x.test/events?page=3',
    );
  });

  it('keeps a filtered or empty view out of the index', () => {
    const filtered = eventFiltersFromParams(new URLSearchParams('format=online'));
    expect(eventListSeo('https://x.test', '/events', filtered, 1, { total: 5 })).toEqual({
      canonical: 'https://x.test/events?format=online',
      robots: 'noindex, follow',
    });
    expect(eventListSeo('https://x.test', '/events', bare, 1, { total: 0 }).robots).toBe('noindex, follow');
  });

  it('does not count the landing kind as a filter', () => {
    const landing = { ...bare, kind: ['ctf'] };
    expect(eventListSeo('https://x.test', '/events/ctf', landing, 1, { landing: true, total: 5 })).toEqual({
      canonical: 'https://x.test/events/ctf',
      robots: undefined,
    });
  });
});

describe('eventLanding', () => {
  it('finds each landing by its path', () => {
    for (const landing of EVENT_LANDINGS) expect(eventLanding(landing.path)).toBe(landing);
  });
});

describe('formatEventDates', () => {
  // Intl puts thin spaces around the range dash; compare on plain ones.
  const formatEventDates = (...args: Parameters<typeof formatRange>) => formatRange(...args).replace(/\u2009/g, ' ');
  it('collapses what the two ends share', () => {
    expect(formatEventDates('2027-01-08T22:00:00Z', '2027-01-10T22:00:00Z', 'en')).toBe('Jan 8 – 10, 2027');
  });

  it('spans months and years in full', () => {
    expect(formatEventDates('2026-12-30T10:00:00Z', '2027-01-02T10:00:00Z', 'en')).toBe('Dec 30, 2026 – Jan 2, 2027');
  });

  // UTC, so the server render and the hydrated page agree on the day.
  it('reads the calendar day in UTC', () => {
    expect(formatEventDates('2026-07-15T21:00:00-03:00', null, 'en')).toBe('Jul 16, 2026');
  });

  it('shows one day for a missing, same-day or inverted end', () => {
    expect(formatEventDates('2027-01-08T10:00:00Z', null, 'en')).toBe('Jan 8, 2027');
    expect(formatEventDates('2027-01-08T10:00:00Z', '2027-01-08T18:00:00Z', 'en')).toBe('Jan 8, 2027');
    expect(formatEventDates('2027-01-08T10:00:00Z', '2027-01-01T10:00:00Z', 'en')).toBe('Jan 8, 2027');
  });

  it('formats in the given locale', () => {
    expect(formatEventDates('2027-01-08T10:00:00Z', null, 'de')).toBe('8. Jan. 2027');
  });

  it('returns empty for an unparseable start', () => {
    expect(formatEventDates('not a date', null, 'en')).toBe('');
  });
});

describe('upcomingDeadline', () => {
  const now = new Date('2027-01-01T12:00:00Z');

  it('counts the days to registration closing', () => {
    expect(upcomingDeadline(event({ registration_ends_at: '2027-01-04T10:00:00Z' }), 'en', now)).toBe(
      'Registration closes in 3 days',
    );
  });

  it('says "within a day" under 24 hours', () => {
    expect(upcomingDeadline(event({ registration_ends_at: '2027-01-02T06:00:00Z' }), 'en', now)).toBe(
      'Registration closes within a day',
    );
  });

  it('falls back to the CFP when registration is past or unknown', () => {
    const e = event({ registration_ends_at: '2026-12-01T00:00:00Z', cfp_ends_at: '2027-01-11T12:00:00Z' });
    expect(upcomingDeadline(e, 'en', now)).toBe('CFP closes in 10 days');
  });

  it('shows a far deadline as a date', () => {
    expect(upcomingDeadline(event({ registration_ends_at: '2027-06-01T00:00:00Z' }), 'en', now)).toBe(
      'Registration closes on Jun 1, 2027',
    );
  });

  it('is null when nothing is ahead', () => {
    expect(upcomingDeadline(event(), 'en', now)).toBeNull();
    expect(upcomingDeadline(event({ cfp_ends_at: '2026-01-01T00:00:00Z' }), 'en', now)).toBeNull();
  });
});

describe('eventPlace', () => {
  it('names the city and country for an in-person event', () => {
    expect(eventPlace(event(), countryName)).toBe('In person · Toronto, Canada');
  });

  it('says only "Online" for an online event', () => {
    expect(eventPlace(event({ format: 'online', city: undefined, country: undefined }), countryName)).toBe('Online');
  });

  it('falls back to the venue as worded', () => {
    expect(eventPlace(event({ format: 'hybrid', city: undefined, country: undefined }), countryName)).toBe(
      'Hybrid · Toronto, Ontario',
    );
  });
});

describe('eventPrize', () => {
  it('shows the worded prize', () => {
    expect(eventPrize(event({ prize: '$120,000' }))).toBe('$120,000');
  });

  it('treats a zero prize as none', () => {
    expect(eventPrize(event({ prize: '$0' }))).toBeNull();
    expect(eventPrize(event({ prize: '0' }))).toBeNull();
  });

  it('falls back to the dollar amount', () => {
    expect(eventPrize(event({ prize_usd: 5000 }))).toBe('$5,000');
    expect(eventPrize(event())).toBeNull();
  });
});

describe('eventJsonLd', () => {
  it('describes an in-person event as an offline Event at a Place', () => {
    const ld = eventJsonLd(
      event({ organizer: 'MLH', summary: 'A weekend of building.', image_url: 'https://i/x.png' }),
    );
    expect(ld).toMatchObject({
      '@type': 'Event',
      name: 'Hack Canada 2027',
      startDate: '2027-01-08T22:00:00Z',
      endDate: '2027-01-10T22:00:00Z',
      eventAttendanceMode: 'https://schema.org/OfflineEventAttendanceMode',
      eventStatus: 'https://schema.org/EventScheduled',
      location: {
        '@type': 'Place',
        name: 'Toronto, Ontario',
        address: { '@type': 'PostalAddress', addressLocality: 'Toronto', addressCountry: 'CA' },
      },
      organizer: { '@type': 'Organization', name: 'MLH' },
      url: 'https://hackcanada.org',
      image: 'https://i/x.png',
      description: 'A weekend of building.',
    });
  });

  it('uses a VirtualLocation online and both when hybrid', () => {
    const online = eventJsonLd(event({ format: 'online', city: undefined, country: undefined, location: undefined }));
    expect(online.eventAttendanceMode).toBe('https://schema.org/OnlineEventAttendanceMode');
    expect(online.location).toEqual({ '@type': 'VirtualLocation', url: 'https://hackcanada.org' });

    const hybrid = eventJsonLd(event({ format: 'hybrid' }));
    expect(hybrid.eventAttendanceMode).toBe('https://schema.org/MixedEventAttendanceMode');
    expect(hybrid.location).toHaveLength(2);
  });

  it('omits what the event does not state', () => {
    const ld = eventJsonLd(event({ ends_at: null }));
    expect(ld).not.toHaveProperty('endDate');
    expect(ld).not.toHaveProperty('organizer');
    expect(ld).not.toHaveProperty('image');
    expect(ld).not.toHaveProperty('description');
  });
});
