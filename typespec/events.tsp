import "@typespec/http";
import "@typespec/openapi";

using Http;
using TypeSpec.OpenAPI;

namespace Freehire;

/** A tech event: a hackathon, conference, CTF, programming contest or competition. */
model TechEvent {
  /** Stable URL key of the event page (`/events/{slug}`). */
  slug: string;

  /** `hackathon`, `conference`, `ctf`, `contest` or `competition`. */
  kind: string;

  title: string;

  /** The event's own page, where one registers. */
  url: string;

  /** Platform it was crawled from (`devpost`, `mlh`, `confstech`, …). */
  source: string;

  /** Plain-text summary, at most a few hundred characters. Absent when the source has none. */
  summary?: string;

  organizer?: string;
  image_url?: string;
  starts_at: utcDateTime;

  /** Null when the source gives no end. */
  ends_at: utcDateTime | null;

  /** `online`, `in_person` or `hybrid`. */
  format: string;

  /** The venue as the source words it. */
  location?: string;

  city?: string;

  /** Lowercase ISO alpha-2, absent when unknown or online. */
  country?: string;

  /** Last moment to register or submit, when the source says. */
  registration_ends_at: utcDateTime | null;

  /** Where to submit a talk (conferences). */
  cfp_url?: string;

  /** When the call for papers closes. */
  cfp_ends_at: utcDateTime | null;

  /** The prize pool as the source words it (`$120,000`). */
  prize?: string;

  /** The prize pool in US dollars, when it is stated in dollars. */
  prize_usd: int64 | null;

  themes: string[];

  /** Registered participants, when the source counts them. */
  participants: int64 | null;

  /** Set once the event is over or was withdrawn; its page still answers. */
  closed_at: utcDateTime | null;
}

/** One event page in the sitemap. */
model TechEventSitemapEntry {
  slug: string;
  lastmod: utcDateTime;
}

// The public event list.
/**
 * Upcoming and running hackathons, conferences, CTFs and programming contests, crawled from
 * public event platforms several times a day. The same event listed on two platforms appears
 * once. Soonest first; `sort=deadline` orders by the nearest registration or CFP close still
 * ahead. Repeat a facet param to OR its values (`kind=hackathon&kind=ctf`).
 */
@summary("List upcoming tech events: hackathons, conferences, CTFs, contests.")
@useAuth(NoAuth)
@tag("Events")
@opExample(#{
  returnType: #{
    data: #[
      #{
        slug: "hack-canada-2027-1a2b3c4d",
        kind: "hackathon",
        title: "Hack Canada 2027",
        url: "https://hackcanada.org",
        source: "mlh",
        starts_at: utcDateTime.fromISO("2027-01-08T22:00:00Z"),
        ends_at: utcDateTime.fromISO("2027-01-10T22:00:00Z"),
        format: "in_person",
        location: "Toronto, Ontario",
        city: "Toronto",
        country: "ca",
        registration_ends_at: null,
        cfp_ends_at: null,
        prize_usd: null,
        themes: #["Hardware"],
        participants: null,
        closed_at: null,
      }
    ],
    meta: #{ total: 1, limit: 20, offset: 0 },
  },
})
@route("/events")
@get
op listEvents(
  /** Words to match in the title, organizer, themes and summary. (e.g. `ai`) */
  @query q?: string,

  /** `hackathon`, `conference`, `ctf`, `contest` or `competition`; repeatable. */
  @query kind?: string,

  /** `online`, `in_person` or `hybrid`; repeatable. */
  @query format?: string,

  /** Lowercase ISO alpha-2 country of the venue; repeatable. (e.g. `de`) */
  @query country?: string,

  /** A theme as the source names it; repeatable. (e.g. `Machine Learning/AI`) */
  @query theme?: string,

  /** `true` keeps only conferences whose call for papers is still open. */
  @query open_cfp?: string,

  /** `start` (default) or `deadline`. */
  @query sort?: string,

  /** Page size, 1–100. (e.g. `20`) */
  @query limit?: string,

  /** Rows to skip. (e.g. `0`) */
  @query offset?: string,
): List<TechEvent> | Problem;

// One event page.
/** One event by slug, also after it is over (`closed_at` is then set). `404` when unknown. */
@summary("Get one tech event.")
@useAuth(NoAuth)
@tag("Events")
@route("/events/{slug}")
@get
op getEvent(@path slug: string): Data<TechEvent> | Problem;

// The sitemap's list of event pages.
/** Every open event page's slug with its last crawl time, for the sitemap. */
@summary("List open event slugs for the sitemap.")
@useAuth(NoAuth)
@tag("Events")
@extension("x-audience", "hidden")
@route("/events/sitemap")
@get
op eventSitemap(): Data<TechEventSitemapEntry[]> | Problem;
