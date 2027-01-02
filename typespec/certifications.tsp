import "@typespec/http";
import "@typespec/openapi";

using Http;
using TypeSpec.OpenAPI;

namespace Freehire;

/** A professional certification, with how many open postings name it. */
model Certification {
  /** Stable URL key of the certification page (`/certifications/{slug}`). */
  slug: string;

  name: string;

  /** Who awards it (`AWS`, `ISC2`, `PMI`, …). */
  issuer: string;

  /**
   * `cloud`, `security`, `devops`, `data`, `networking`, `project_management`, `agile`,
   * `finance`, `safety` or `other`.
   */
  category: string;

  /** `foundational`, `associate`, `professional` or `expert`; absent when it has no level. */
  level?: string;

  /** The issuer's own page. */
  url: string;

  summary?: string;

  skills: string[];

  /**
   * The phrase the job search finds this certification by: `job_count` is the total of
   * `/jobs/search?q="<search_phrase>"`. Absent when the name cannot be searched reliably.
   */
  search_phrase?: string;

  /** Open postings matching the phrase at the last count. Null when not counted. */
  job_count: int64 | null;

  job_count_at: utcDateTime | null;

  /** Set once its issuer's list stopped carrying it; its page still answers. */
  closed_at: utcDateTime | null;
}

/** One issuer of the list's filter. */
model CertificationIssuer {
  name: string;

  /** How many certifications it has listed. */
  certifications: int64;
}

/** A page of certifications, with the issuers a filter can name. */
model CertificationList {
  data: Certification[];
  meta: ListMeta;
  issuers: CertificationIssuer[];
}

/** One certification page in the sitemap. */
model CertificationSitemapEntry {
  slug: string;
  lastmod: utcDateTime;
}

// The public certification list.
/**
 * Professional certifications (cloud, security, project management, finance, safety and
 * more), each with the number of open postings that name it. Most asked for first;
 * `sort=name` orders alphabetically. Repeat a facet param to OR its values.
 */
@summary("List certifications by job demand.")
@useAuth(NoAuth)
@tag("Certifications")
@opExample(#{
  returnType: #{
    data: #[
      #{
        slug: "cissp",
        name: "Certified Information Systems Security Professional (CISSP)",
        issuer: "ISC2",
        category: "security",
        level: "expert",
        url: "https://www.isc2.org/certifications/cissp",
        skills: #["cybersecurity"],
        search_phrase: "CISSP",
        job_count: 12000,
        job_count_at: utcDateTime.fromISO("2027-01-02T03:00:00Z"),
        closed_at: null,
      }
    ],
    meta: #{ total: 1, limit: 20, offset: 0 },
    issuers: #[#{ name: "ISC2", certifications: 6 }],
  },
})
@route("/certifications")
@get
op listCertifications(
  /** Words to match in the name, issuer, skills and summary. (e.g. `kubernetes`) */
  @query q?: string,

  /** Issuer name, any case; repeatable. (e.g. `AWS`) */
  @query issuer?: string,

  /**
   * `cloud`, `security`, `devops`, `data`, `networking`, `project_management`, `agile`,
   * `finance`, `safety` or `other`; repeatable. (e.g. `security`)
   */
  @query category?: string,

  /** `foundational`, `associate`, `professional` or `expert`; repeatable. */
  @query level?: string,

  /** `demand` (default) or `name`. */
  @query sort?: string,

  /** Page size, 1–100. (e.g. `20`) */
  @query limit?: string,

  /** Rows to skip. (e.g. `0`) */
  @query offset?: string,
): CertificationList | Problem;

// One certification page.
/** One certification by slug, also after it is withdrawn (`closed_at` is then set). `404` when unknown. */
@summary("Get one certification.")
@useAuth(NoAuth)
@tag("Certifications")
@route("/certifications/{slug}")
@get
op getCertification(@path slug: string): Data<Certification> | Problem;

// The sitemap's list of certification pages.
/** Every listed certification's slug with the last time its source named it, for the sitemap. */
@summary("List certification slugs for the sitemap.")
@useAuth(NoAuth)
@tag("Certifications")
@extension("x-audience", "hidden")
@route("/certifications/sitemap")
@get
op certificationSitemap(): Data<CertificationSitemapEntry[]> | Problem;
