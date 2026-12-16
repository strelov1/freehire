import "@typespec/http";

using Http;

namespace Freehire;

// The caller's single profile: what they are looking for. Readable with a session or an
// API key; written and cleared with the session cookie only. A save replaces the whole
// profile; `specializations` and `skills` must be arrays (null or absent is a 400).

/** A geographic reach: regions and/or ISO country codes. Empty means worldwide. */
model GeoSet {
  regions?: string[];
  countries?: string[];
}

/** The current single place: an ISO country code and a free-text city. */
model BaseLocation {
  country?: string;
  city?: string;
}

/** The willingness to move. Open with empty targets means anywhere. */
model Relocation {
  open: boolean;
  regions?: string[];
  countries?: string[];
  cities?: string[];
}

/**
 * Where and how the caller wants to work, as it is stored and echoed back: normalised,
 * with `remote`, `base` and `relocation` always present and empty lists left out. Every
 * member is optional on a save, and an entirely empty block clears it.
 */
model LocationPreferences {
  work_modes?: string[];
  remote: GeoSet;
  base: BaseLocation;
  relocation: Relocation;
}

/** The profile as saved. */
model ProfileUpdate {
  /** One or more job categories (max 5). (e.g. `["backend"]`) */
  specializations?: string[] | null;
  /** Canonical skill tokens (non-empty). (e.g. `["go","postgresql"]`) */
  skills?: string[] | null;
  seniorities?: string[] | null;
  excluded_skills?: string[] | null;
  excluded_sources?: string[] | null;
  /**
   * Preferred vacancy languages as two-letter codes (max 200); empty or omitted means any
   * language. (e.g. `["en","ru"]`)
   */
  job_languages?: string[] | null;
  /**
   * Deprecated and ignored: the list changes only through `/me/profile/excluded-companies`,
   * so a save from a stale page cannot erase a hidden company. Still accepted, and named in
   * `meta.ignored_fields` when sent.
   */
  excluded_companies?: string[] | null;
  /** Shaped like LocationPreferences; null or absent keeps none. */
  location_preferences?: unknown;
}

/** The exact job titles to follow. */
model ProfileTitlesUpdate {
  /** Up to 5 job titles as postings name them; `[]` clears them. (e.g. `["Product Owner"]`) */
  titles: string[];
}

/** The company to hide from the match feeds. */
model ExcludeCompanyRequest {
  /** The company's slug. (e.g. `acme`) */
  company_slug: string;
}

/** The meta of a save: the body fields that were read and not applied. */
model IgnoredFieldsMeta {
  ignored_fields?: string[];
}

/** One work-history entry of the contact-free CV. */
model ProfileExperience {
  title?: string;
  company?: string;
  location?: string;
  start?: PeriodDate;
  end?: PeriodDate;
  current?: boolean;
  summary?: string;
  highlights?: string[];
  stack?: string[];
}

model ProfileEducation {
  degree?: string;
  institution?: string;
  year?: PeriodDate;
}

model ProfileProject {
  name?: string;
  link?: string;
  highlights?: string[];
}

/** The caller's CV without contacts: what they have done. */
model ProfileCV {
  headline?: string;
  location?: string;
  summary?: string;
  total_years?: int64;
  experience?: ProfileExperience[];
  education?: ProfileEducation[];
  languages?: string[];
  skills?: string[];
  certifications?: string[];
  projects?: ProfileProject[];
}

/** Where the CV says the caller IS, as the location dictionary resolved it. Read-only. */
model DerivedLocation {
  countries: string[];
  regions: string[];
  cities: string[];
}

model Profile {
  specializations: string[];
  skills: string[];
  seniorities: string[];
  excluded_skills: string[];
  excluded_sources: string[];
  job_languages: string[];
  excluded_companies: string[];

  /**
   * Exact job titles the caller follows (max 5). When set they narrow the match feed and the
   * profile alert to postings with one of these titles, whatever their specialization.
   * Written only by `PUT /me/profile/titles`.
   */
  titles: string[];

  /**
   * What the caller asserted, shaped like LocationPreferences, sent exactly as stored;
   * null when they set none.
   */
  location_preferences: unknown;

  /** What was derived from their CV; null when there is no current structured CV. */
  derived_location: DerivedLocation | null;

  /**
   * The contact-free CV, shaped like ProfileCV, sent exactly as the CV store writes it;
   * null when no current structure exists.
   */
  cv: unknown;

  created_at: utcDateTime | null;
  updated_at: utcDateTime | null;
}

/** `data` is null before the first save. */
@summary("Your career profile, or null if you have not saved one.")
@useAuth(SessionOrKey)
@tag("Account")
@opExample(#{
  returnType: #{
      data: #{
        specializations: #[
          "backend",
        ],
        skills: #[
          "go",
          "postgresql",
        ],
        seniorities: #[],
        excluded_skills: #[],
        excluded_sources: #[],
        job_languages: #[],
        excluded_companies: #[],
        titles: #[],
        location_preferences: #{
          work_modes: #[
            "remote",
          ],
          remote: #{},
          base: #{
            country: "DE",
          },
          relocation: #{
            open: false,
          },
        },
        derived_location: null,
        cv: null,
        created_at: utcDateTime.fromISO("2026-06-19T10:00:00Z"),
        updated_at: utcDateTime.fromISO("2026-06-19T10:00:00Z"),
      },
    },
})
@route("/me/profile")
@get
op getProfile(): {
  data: Profile | null;
} | Problem;

// Creates or replaces the profile.
/**
 * The whole profile is replaced on each save. An unknown specialization (must be a job
 * category), empty skills, or an out-of-vocabulary location value is a `400`.
 */
@summary("Create or replace your profile.")
@tag("Account")
@opExample(#{
  returnType: #{
      data: #{
        specializations: #[
          "backend",
        ],
        skills: #[
          "go",
          "postgresql",
        ],
        seniorities: #[],
        excluded_skills: #[],
        excluded_sources: #[],
        job_languages: #[],
        excluded_companies: #[],
        titles: #[],
        location_preferences: null,
        derived_location: null,
        cv: null,
        created_at: null,
        updated_at: null,
      },
    },
})
@route("/me/profile")
@put
op putProfile(@body body: ProfileUpdate): {
  data: Profile;
  meta?: IgnoredFieldsMeta;
} | Problem;

/**
 * Replaces `titles`, creating a minimal profile when there is none. Saved titles narrow the
 * match feed and the profile alert to postings with one of these titles, whatever their
 * specialization. Each title has its double quotes dropped and its spaces folded, and a title
 * repeating another in any letter case is dropped. `400` for more than 5 titles, one over
 * 100 characters, or titles too long together for the profile alert's query, where a
 * non-Latin character counts six to nine times. Cookie-only.
 */
@summary("Set the job titles you follow.")
@tag("Account")
@opExample(#{ parameters: #{ body: #{ titles: #["Product Owner", "Product Manager"] } } })
@route("/me/profile/titles")
@put
op putProfileTitles(@body body: ProfileTitlesUpdate): Data<Profile> | Problem;

/**
 * Adds the company to `excluded_companies`, creating a minimal profile when there is none.
 * Repeating it is safe and changes nothing. `400` for a blank or over-long slug, `409` when
 * the list already holds 200 other companies. Cookie-only.
 */
@summary("Hide a company from your matches.")
@tag("Account")
@opExample(#{ parameters: #{ body: #{ company_slug: "acme" } } })
@route("/me/profile/excluded-companies")
@post
op excludeCompany(@body body: ExcludeCompanyRequest): Data<Profile> | Problem;

/**
 * Removes the company from `excluded_companies`. Idempotent; `data` is null when the caller
 * has no profile. Cookie-only.
 */
@summary("Restore a hidden company.")
@tag("Account")
@route("/me/profile/excluded-companies/{company_slug}")
@delete
op restoreCompany(@path company_slug: string): {
  data: Profile | null;
} | Problem;

// Clears the profile. Idempotent: deleting when none exists is still a 204.
/** Returns `204 No Content`. */
@summary("Clear your profile (idempotent).")
@tag("Account")
@route("/me/profile")
@delete
op deleteProfile(): {
  @statusCode _: 204;
} | Problem;

/**
 * The whole profile as one JSON document (`format: "freehire.profile"`, `version: 1`), to keep
 * or to load back with `POST /me/profile/import`. Save the value of `data` as the import
 * document. Three sections:
 *
 * - `profile`: the job-search preferences (specializations, skills, seniorities, excluded
 *   skills, sources and companies, job languages, followed titles, location preferences).
 * - `about`: the profile text: headline, summary, total years, languages, certifications,
 *   education.
 * - `experience`: the experience bank: `employments` (each with its `achievements`) and
 *   `unplaced` achievements. Every achievement carries its `provenance`.
 *
 * `profile` and `about` are left out when there is nothing in them; `experience` is present
 * whenever it is asked for, empty lists included. In `about`, a field the user cleared on
 * purpose comes as `""` or `[]`, so loading the document restores the clear. Unset text and
 * total years are omitted, and unset lists are `null`. Contacts (name, email, phone, links)
 * are never exported. `400` for an unknown section.
 */
@summary("Export your profile and experience bank as JSON.")
@useAuth(SessionOrKey)
@tag("Account")
@opExample(#{
  parameters: #{ sections: "profile,experience" },
  returnType: #{
    data: #{
      format: "freehire.profile",
      version: 1,
      exported_at: "2026-12-09T10:00:00Z",
      profile: #{
        specializations: #["backend"],
        skills: #["go", "postgresql"],
        seniorities: #["senior"],
        excluded_skills: #[],
        excluded_sources: #[],
        excluded_companies: #[],
        titles: #[],
        job_languages: #["en"],
        location_preferences: #{ work_modes: #["remote"] },
      },
      experience: #{
        employments: #[
          #{
            kind: "job",
            company: "Acme",
            role: "Senior Backend Engineer",
            start: #{ year: 2023, month: 2 },
            current: true,
            achievements: #[
              #{
                claim: "Cut p99 checkout latency by 40%",
                metrics: #["40%"],
                skills: #["go"],
                provenance: "cv_import",
              },
            ],
          },
        ],
        unplaced: #[],
      },
    },
  },
})
@route("/me/profile/export")
@get
op exportProfile(
  /** Comma-separated sections to export: `profile`, `about`, `experience`. Default: all three. */
  @query sections?: string,
): Data<unknown> | Problem;

/**
 * Send the export response's `data` object as the request body. You can send any subset of
 * the three sections and any subset of the places and achievements. If you provide a
 * `version`, it must be `1`.
 *
 * - `profile` and `about`: a field that is sent replaces the stored one (`[]` clears a
 *   list); a field left out, or `null`, is kept. `location_preferences: null` clears it.
 *   Skills the skill dictionary does not know are not saved and come back in
 *   `not_in_dictionary`.
 * - `experience` is additive: a place matches an existing one on company and role (only its
 *   blank fields are filled). Achievement matching ignores case, punctuation and whitespace.
 *   Matched achievements are skipped, and nothing is deleted. A large bank can be sent in several calls, and
 *   repeating a call changes nothing. From the user's own session an achievement's
 *   `provenance` can only lower its standing: one marked `agent_inferred` (or with an unknown
 *   label) stays out of CVs until confirmed, any other is recorded as `manual`. Through an API
 *   key every imported achievement is recorded as `agent_inferred`.
 * - `experience` is applied first, so a `profile.skills` list sent in the same call is the
 *   one that stays (new achievements otherwise add their skills to the profile).
 *
 * Each section is applied on its own; `imported` lists those that landed and `failed` the
 * reason for any that failed. If an experience or preferences write fails after applying some
 * changes, those changes stay and the report identifies the failed section. The experience
 * report also includes the counts. `400` for a malformed document, `413` past 300 places or
 * 3000 achievements in one call.
 */
@summary("Import a profile and experience bank from JSON, whole or in parts.")
@useAuth(SessionOrKey)
@tag("Account")
@opExample(#{
  parameters: #{
    body: #{
      experience: #{
        employments: #[
          #{
            kind: "job",
            company: "Acme",
            role: "Senior Backend Engineer",
            achievements: #[#{ claim: "Cut p99 checkout latency by 40%" }],
          },
        ],
      },
    },
  },
  returnType: #{
    data: #{
      imported: #["experience"],
      experience: #{
        employments_created: 1,
        employments_matched: 0,
        achievements_created: 1,
        achievements_skipped: 0,
      },
    },
  },
})
@route("/me/profile/import")
@post
op importProfile(@body body: unknown): Data<unknown> | Problem;
