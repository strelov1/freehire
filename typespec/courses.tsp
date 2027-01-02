import "@typespec/http";
import "@typespec/openapi";

using Http;
using TypeSpec.OpenAPI;

namespace Freehire;

/** An online course or learning path from a public course catalogue. */
model Course {
  /** Stable URL key of the course page (`/courses/{slug}`). */
  slug: string;

  /** Catalogue it was read from: `coursera`, `mit-learn` or `microsoft-learn`. */
  source: string;

  title: string;

  /** The course's own page on its catalogue. */
  url: string;

  /** The organisation that teaches it. */
  provider?: string;

  /** Plain-text summary, at most a few hundred characters. */
  summary?: string;

  /** `beginner`, `intermediate` or `advanced`; absent when the source does not say. */
  level?: string;

  /** ISO 639-1 teaching language, absent when unknown. */
  language?: string;

  /** Total study time in hours, when the source states one figure. */
  duration_hours: float64 | null;

  /** Whether the course can be taken for free; null when the source does not say. */
  is_free: boolean | null;

  image_url?: string;

  /** Canonical skill slugs, the same vocabulary as job skills. */
  skills: string[];

  /** Certifications the source says the course prepares for. */
  certifications: string[];

  /** Set once the source stopped listing the course; its page still answers. */
  closed_at: utcDateTime | null;
}

/** One course page in the sitemap. */
model CourseSitemapEntry {
  slug: string;

  /** When the course was first listed. */
  lastmod: utcDateTime;
}

// The public course list.
/**
 * Online courses and learning paths from Coursera, MIT Learn and Microsoft Learn, read once
 * a day. Best match first under `q`, else newest first. Repeat a facet param to OR its
 * values.
 */
@summary("List online courses and learning paths.")
@useAuth(NoAuth)
@tag("Courses")
@opExample(#{
  returnType: #{
    data: #[
      #{
        slug: "take-your-first-steps-with-f-1a2b3c4d",
        source: "microsoft-learn",
        title: "Take your first steps with F#",
        url: "https://learn.microsoft.com/en-us/training/paths/fsharp-first-steps/",
        provider: "Microsoft",
        level: "beginner",
        language: "en",
        duration_hours: 1.7,
        is_free: true,
        skills: #["fsharp"],
        certifications: #[],
        closed_at: null,
      }
    ],
    meta: #{ total: 1, limit: 20, offset: 0 },
  },
})
@route("/courses")
@get
op listCourses(
  /**
   * Words to match in the title, provider, summary and skills; a course titled exactly so
   * comes first, then titles holding the words. Only the first 200 characters are read.
   * (e.g. `kubernetes`)
   */
  @query q?: string,

  /** The teaching organisation, exactly as listed; repeatable. (e.g. `Microsoft`) */
  @query provider?: string,

  /** `coursera`, `mit-learn` or `microsoft-learn`; repeatable. */
  @query source?: string,

  /** ISO 639-1 teaching language; repeatable. (e.g. `en`) */
  @query language?: string,

  /** `beginner`, `intermediate` or `advanced`; repeatable. */
  @query level?: string,

  /** Canonical skill slug; repeatable. (e.g. `python`) */
  @query skill?: string,

  /** Canonical certification slug; repeatable. (e.g. `azure-solutions-architect`) */
  @query certification?: string,

  /** Page size, 1–100. (e.g. `20`) */
  @query limit?: string,

  /** Rows to skip. (e.g. `0`) */
  @query offset?: string,
): List<Course> | Problem;

// One course page.
/** One course by slug, also after it is closed (`closed_at` is then set). `404` when unknown. */
@summary("Get one course.")
@useAuth(NoAuth)
@tag("Courses")
@route("/courses/{slug}")
@get
op getCourse(@path slug: string): Data<Course> | Problem;

// The sitemap's list of course pages.
/** Open course slugs, up to 40000 from `offset`: one sitemap file. */
@summary("List open course slugs for the sitemap.")
@useAuth(NoAuth)
@tag("Courses")
@extension("x-audience", "hidden")
@route("/courses/sitemap")
@get
op courseSitemap(@query offset?: string): Data<CourseSitemapEntry[]> | Problem;
