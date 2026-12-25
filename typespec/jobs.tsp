import "@typespec/http";
import "@typespec/openapi";

using Http;
using TypeSpec.OpenAPI;

namespace Freehire;

// The public job catalogue reads and the moderator-authored job writes. A job is the
// `Job` model (job-wire.tsp, the jobview wire shape of internal/job/jobview), shared with
// search and the MCP tools.

/** The posting a page URL is, when the catalogue carries it. */
model JobFoundPosting {
  public_slug: string;
}

model JobFindMeta {
  /** Whether the URL sits on an ATS board freehire knows how to crawl. */
  ats_board: boolean;
}

/** `data` is null when the posting cannot be identified, and then `meta` says whether the board is crawlable. */
model JobFindResult {
  data: JobFoundPosting | null;
  meta?: JobFindMeta;
}

/** One per-city opening folded under a canonical job. */
model JobCopy {
  public_slug: string;
  location: string;
  apply_url: string;
  posted_at: utcDateTime | null;
}

model JobCopiesMeta {
  /** The whole closure's open size, even when the list is a capped page. A lower bound when `total_capped` is true. */
  total: int64;

  /** Present and true when the group is larger than the 1000 openings this endpoint reads: `total` then means "at least this many", and paging ends at it. */
  total_capped?: boolean;
}

model JobCopiesPage {
  data: JobCopy[];
  meta: JobCopiesMeta;
}

/** The moderator create body. url, title and company are required, and the service refuses a request without them. */
model JobCreate {
  /** Link to the posting. (e.g. `https://acme.com/careers/123`) */
  url?: string;
  /** Source label. (e.g. `manual`) */
  source?: string;
  /** Job title. (e.g. `Senior Go Engineer`) */
  title?: string;
  /** Company name. (e.g. `Acme`) */
  company?: string;
  /** Free-text location. */
  location?: string;
  /** Whether the role is remote. */
  remote?: boolean;
  /** Job description. */
  description?: string;
  /** Posting date. */
  posted_at?: utcDateTime | null;
  skills?: string[];
  regions?: string[];
  cities?: string[];
  work_mode?: string;
  employment_type?: string;
  seniority?: string;
  salary_min?: int64 | null;
  salary_max?: int64 | null;
  salary_currency?: string;
  salary_period?: string;
}

/** The moderator edit body: a field left out or null is unchanged. */
model JobUpdate {
  title?: string | null;
  company?: string | null;
  location?: string | null;
  remote?: boolean | null;
  description?: string | null;
  posted_at?: utcDateTime | null;
}

/** One transition of a posting, as the change feed reports it. */
model JobChange {
  public_slug: string;
  /**
   * The change's order for this posting. Changes to different postings are not ordered by
   * it, and the feed can serve one posting's changes out of order: apply a change only when
   * its `seq` is greater than the last one you applied for that `public_slug`, and skip it
   * otherwise (which also makes a repeated change harmless).
   */
  seq: int64;
  /**
   * `opened`: the posting entered the catalogue. `closed`: it stopped being listed (taken
   * down, or it became a duplicate or private). `reopened`: it is listed again (its source
   * listed it again, a moderator reopened it, or it is no longer a duplicate).
   */
  kind: "opened" | "closed" | "reopened";
  /** When the change was recorded. */
  at: utcDateTime;
  /** Why a `closed` change happened (e.g. `unseen`, `expired`, `duplicate`, `private`); absent on the other kinds. */
  closed_reason?: string;
}

model JobChangesMeta {
  limit: int64;
  /** True when more changes are waiting; fetch again with `next_cursor`. */
  has_more: boolean;
  /**
   * Pass back as `cursor` for the next page. Always present, even on an empty page: store it
   * and resume from it later, however long the feed stays quiet.
   */
  next_cursor: string;
  /** The oldest change the feed holds: it starts when it was introduced, and `since` cannot reach before it. */
  available_since?: utcDateTime;
}

model JobChangesPage {
  data: JobChange[];
  meta: JobChangesMeta;
}

// The newest open jobs. It reads no filter: a param other than the page ones is
// reported in `meta.ignored_params`.
/**
 * Takes no filters at all — `limit` and `offset` are the whole vocabulary. Anything else
 * is ignored rather than refused, and listed in `meta.ignored_params`: a filter param
 * sent here returns the entire catalogue, which is indistinguishable from a narrow result
 * unless you check. Use `/jobs/search` to filter.
 */
@summary("List jobs, newest first, with limit/offset pagination.")
@useAuth(NoAuth)
@opExample(#{
  returnType: #{
    data: #[
      #{
        public_slug: "senior-go-engineer-acme-1a2b",
        source: "greenhouse",
        manually_added: false,
        external_id: "123",
        url: "https://boards.greenhouse.io/acme/jobs/123",
        title: "Senior Go Engineer",
        company: "Acme",
        company_slug: "acme",
        location: "Remote — EU",
        description: "...",
        countries: #["DE"],
        regions: #["eu"],
        work_mode: "remote",
        skills: #["go", "postgresql"],
        cities: #["Berlin"],
        collections: #["yc"],
        is_tech: "tech",
        posted_at: utcDateTime.fromISO("2026-06-18T00:00:00Z"),
        created_at: utcDateTime.fromISO("2026-06-18T09:12:00Z"),
        updated_at: utcDateTime.fromISO("2026-06-18T09:12:00Z"),
        closed_at: null,
        enrichment: #{
          summary: "...",
          seniority: "senior",
          category: "backend",
          employment_type: "full_time",
          relocation: "not_supported",
          visa_sponsorship: false,
          experience_years_min: 5,
          english_level: "b2",
          education_level: "bachelor",
          domains: #["fintech"],
          posting_language: "en",
          company_type: "product",
          company_size: "51-200",
          salary_min: 90000,
          salary_max: 130000,
          salary_currency: "EUR",
          salary_period: "year",
        },
        enriched_at: utcDateTime.fromISO("2026-06-18T09:20:00Z"),
        enrichment_version: 7,
        view_count: 42,
        applied_count: 8,
        reality: #{
          class: "fresh",
          age_days: 3,
          repost_count: 0,
          mass_posting_count: 0,
          fake_freshness: false,
        },
      },
    ],
    meta: #{
      total: 4213,
      limit: 20,
      offset: 0,
    },
  },
})
@tag("Jobs")
@route("/jobs")
@get
op listJobs(
  /** Page size, 1–100. (e.g. `20`) */
  @query limit?: string,
  /** Rows to skip. (e.g. `0`) */
  @query offset?: string,
): List<Job> | Problem;

// The change feed of the catalogue: what opened, closed and reopened. Registered before
// /jobs/{slug} so the literal is not read as a slug.
/**
 * Every opening, closing and reopening of a public, canonical posting, oldest first, so a
 * mirror of the catalogue can stay in sync and delist what closed. Start with `since`
 * (an RFC 3339 time, at most 30 days back), then follow `meta.next_cursor` as `cursor`:
 * the cursor is a keyset position, so a walk never skips or repeats a change while new
 * ones arrive. A change is served only once its transaction has committed and every older
 * one has finished, so it appears a moment after it happens (see the data freshness section). Per
 * posting, apply a change only when its `seq` is greater than the last you applied. A cursor
 * never expires. `since` only picks the starting point of the first call, and
 * can include a few changes from just before it: from then on, resume from the cursor, not from a time.
 */
@summary("Change feed: postings that opened, closed or reopened.")
@useAuth(NoAuth)
@opExample(#{
  parameters: #{
    since: "2026-06-19T00:00:00Z",
  },
  returnType: #{
    data: #[
      #{
        public_slug: "senior-go-engineer-acme-1a2b",
        seq: 98765,
        kind: "closed",
        at: utcDateTime.fromISO("2026-06-20T04:10:00Z"),
        closed_reason: "unseen",
      },
    ],
    meta: #{
      limit: 100,
      has_more: false,
      next_cursor: "djE6MTIzNDU6OTg3",
      available_since: utcDateTime.fromISO("2026-06-01T00:00:00Z"),
    },
  },
})
@tag("Jobs")
@route("/jobs/changes")
@get
op listJobChanges(
  /** Where to start, RFC 3339, at most 30 days back. Required without `cursor`. (e.g. `2026-06-19T00:00:00Z`) */
  @query since?: string,
  /** The `meta.next_cursor` of the previous page; wins over `since`. */
  @query cursor?: string,
  /** Page size, 1–100 (default 100). (e.g. `100`) */
  @query limit?: string,
): JobChangesPage | Problem;

// Resolves the URL of a posting in the wild to a catalogue slug.
/**
 * Answers `{"data": null}` when the posting cannot be identified, rather than 404 — "we
 * do not carry this" is a normal answer here. Used by the extension to tell whether the
 * page you are on is a job we already have. A miss also carries `meta.ats_board`: true
 * when the URL sits on an ATS board freehire knows how to crawl, so a client can tell a
 * posting worth adding from an arbitrary page.
 */
@summary("Resolve a posting URL to a catalogue slug.")
@useAuth(NoAuth)
@opExample(#{
  returnType: #{
    data: #{
      public_slug: "senior-backend-engineer-acme-1a2b",
    },
  },
})
@tag("Jobs")
@route("/jobs/find")
@get
op findJob(/** The posting's URL in the wild. (e.g. `https://boards.greenhouse.io/acme/jobs/123`) */ @query url?: string): JobFindResult | Problem;

/**
 * One job by public slug. A signed-in caller also gets their own vote and auto-apply
 * status. A slug that no longer exists still answers with its posting when its shortcode
 * names exactly one.
 */
@summary("A single job by its public slug (serves closed jobs too).")
@useAuth(NoAuth)
@opExample(#{
  returnType: #{
    data: #{
      public_slug: "senior-go-engineer-acme-1a2b",
      title: "Senior Go Engineer",
      company: "Acme",
      closed_at: null,
    },
  },
})
@tag("Jobs")
@route("/jobs/{slug}")
@get
op getJob(/** The job `public_slug`. (e.g. `senior-go-engineer-acme-1a2b`) */ @path slug: string): Data<Job> | Problem;

/**
 * The job page's beacon, sent from the browser once it has loaded. A visit by a person
 * may queue a stale LinkedIn posting for a liveness re-check; a bot's visit does not.
 * Always answers `204`, whatever the slug, so it tells nothing about a job.
 */
@summary("Mark a job page as viewed in a browser.")
@extension("x-audience", "hidden")
@useAuth(NoAuth)
@tag("Jobs")
@route("/jobs/{slug}/viewed")
@post
op markJobViewed(/** The job `public_slug`. (e.g. `senior-go-engineer-acme-1a2b`) */ @path slug: string): NoContentResponse | Problem;

model ToolJob {
  public_slug: string;
  title: string;
  company: string;
  location?: string;
}

model ResumeReviewRequirement {
  text: string;
  priority: string;
}

model ResumeReviewPosting extends ToolJob {
  skills: string[];
  requirements?: ResumeReviewRequirement[];
}

model InterviewPracticeQuestion {
  prompt: string;
  topic?: string;
}

model InterviewPracticeExample {
  claim: string;
  context?: string;
  metrics?: string[];
  place?: string;
}

model InterviewPrepSheet {
  job: ToolJob;
  questions: InterviewPracticeQuestion[];
  /** Confirmed examples from the caller's Experience Bank. Omitted for guests. */
  examples?: InterviewPracticeExample[];
  examples_unavailable?: boolean;
}

/** Open posting skills and requirements for a CV review performed in the browser. */
@summary("Get an open posting for CV review.")
@useAuth(NoAuth)
@opExample(#{ returnType: #{ data: #{
  public_slug: "senior-go-engineer-acme-1a2b",
  title: "Senior Go Engineer",
  company: "Acme",
  location: "Remote",
  skills: #["go"],
} } })
@tag("Jobs")
@route("/jobs/{slug}/skill-fit")
@get
op getResumeReviewPosting(/** The public posting slug. */ @path slug: string): Data<ResumeReviewPosting> | Problem;

/**
 * Practice questions from a public posting. A signed-in caller can also see examples from their own Experience Bank.
 * For a closed posting, a session cookie and an application in the interview stage are required. Otherwise the endpoint returns 404.
 */
@summary("Get a posting-based interview preparation sheet.")
@useAuth(NoAuth)
@opExample(#{ returnType: #{ data: #{
  job: #{ public_slug: "senior-go-engineer-acme-1a2b", title: "Senior Go Engineer", company: "Acme", location: "Remote" },
  questions: #[#{ prompt: "Which project best prepares you for this role?" }],
} } })
@tag("Jobs")
@route("/jobs/{slug}/interview-prep")
@get
op getInterviewPrep(/** The public posting slug. */ @path slug: string): Data<InterviewPrepSheet> | Problem;

// The open postings a collapsed job stands for, one per city.
/**
 * The per-city openings folded under one canonical card by content-dedup — each keeps its
 * own `location` and `apply_url` so a seeker picks their city. The anchor job itself is
 * included while it is open. An opening folded under another duplicate that has since closed,
 * the anchor too, is left out until a dedup pass moves it. `meta.total` is the whole cluster
 * size on every page that holds an opening, and 0 on a page past the last one. A cluster of
 * more than 1000 openings is read only that far: the answer then carries
 * `meta.total_capped: true`, `meta.total` is a lower bound, and the list holds the openings
 * that were read, ordered by location, not the first of the whole cluster; the anchor job may
 * not be among them.
 */
@summary("Other open postings in the same role cluster (per-city duplicates).")
@useAuth(NoAuth)
@opExample(#{
  returnType: #{
    data: #[
      #{
        public_slug: "senior-go-engineer-acme-1a2b",
        location: "Berlin, Germany",
        apply_url: "https://boards.greenhouse.io/acme/jobs/123",
        posted_at: utcDateTime.fromISO("2026-06-18T00:00:00Z"),
      },
    ],
    meta: #{
      total: 4,
    },
  },
})
@tag("Jobs")
@route("/jobs/{slug}/copies")
@get
op jobCopies(
  /** The job `public_slug`. (e.g. `senior-go-engineer-acme-1a2b`) */
  @path slug: string,
  /** Page size, 1–200 (default 50). (e.g. `50`) */
  @query limit?: string,
  /** Rows to skip. (e.g. `0`) */
  @query offset?: string,
): JobCopiesPage | Problem;

// The application form captured for the job. 404 when none was captured.
/**
 * The questions a candidate will have to answer, shaped for reading. Only captured for a
 * minority of postings (roughly a sixth of technical ATS platforms are readable at all) —
 * no captured form is a `404`, distinguishable from an unknown slug (also `404`, but at
 * the job lookup rather than the form lookup).
 */
@summary("The captured ATS application form for the posting.")
@useAuth(NoAuth)
@opExample(#{
  returnType: #{
    data: #{
      provider: "greenhouse",
      basics: #["resume", "phone", "linkedin"],
      questions: #[
        #{
          text: "Why do you want to work here?",
          required: true,
        },
      ],
    },
  },
})
@tag("Jobs")
@route("/jobs/{slug}/apply-form")
@get
op jobApplyForm(/** The job `public_slug`. (e.g. `senior-go-engineer-acme-1a2b`) */ @path slug: string): Data<unknown> | Problem;

/** Moderators only. Creates a hand-curated vacancy. */
@summary("Create a curated job.")
@useAuth(SessionOrKey)
@extension("x-audience", "moderator")
@opExample(#{
  parameters: #{
    body: #{
      url: "https://acme.com/careers/123",
      title: "Senior Go Engineer",
      company: "Acme",
    },
  },
  returnType: #{
    _: 201,
    body: #{
      data: #{
        public_slug: "senior-go-engineer-acme-1a2b",
        title: "Senior Go Engineer",
        company: "Acme",
        source: "manual",
        manually_added: true,
      },
    },
  },
})
@tag("Jobs")
@route("/jobs")
@post
op createJob(@body body: JobCreate): {
  @statusCode _: 201;
  @body body: Data<Job>;
} | Problem;

/** Moderators only. Edits a manual vacancy by public slug. */
@summary("Edit a curated job.")
@useAuth(SessionOrKey)
@extension("x-audience", "moderator")
@opExample(#{
  parameters: #{
    slug: "<slug>",
    body: #{
      title: "Staff Go Engineer",
    },
  },
  returnType: #{
    data: #{
      public_slug: "senior-go-engineer-acme-1a2b",
      title: "Staff Go Engineer",
      company: "Acme",
    },
  },
})
@tag("Jobs")
@route("/jobs/{slug}")
@patch
op updateJob(/** The job `public_slug`. */ @path slug: string, @body body: JobUpdate): Data<Job> | Problem;
