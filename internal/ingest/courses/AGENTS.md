# internal/ingest/courses

Online courses and learning paths crawled from public course catalogues into the `courses`
table (migration 0363) by `cmd/ingest-courses`, served by `/api/v1/courses`
(`typespec/courses.tsp`, `internal/api/handler/courses.go`) and the `/courses` pages.

## Always true

- **Not a job source.** Nothing here touches `jobs`, `boards`, the pipeline or Meilisearch
  (its disk has no room for another index): search is a generated `tsvector` in Postgres.
- **Nothing is guessed.** Skills come from `internal/dict/skilltag`, read over title and full
  description. A catalogue is not a job board, so a skill spelled like an everyday or a
  scientific word (`angular` momentum, the `spring` term) counts only beside a sign of its
  software sense: `homonyms` in `skills.go`. That list is this package's; the dictionary
  behaves the same for jobs. Certifications are `certification.Mentioned` over title and full description (an exam
  code or a programme's name in either, an acronym only in the title) plus the links
  Microsoft states. No link from a subject alone. A level,
  price or duration the source does not state stays empty or NULL.
- **Closing is by disappearance only:** unseen for three days. `Run` skips the sweep and
  fails the source when it errors, answers nothing, answers under half of its open courses,
  or holds a row the database refuses (that row is skipped and counted, the rest written).
  A re-sighting reopens.
- **An unchanged course is not written.** The disk is tight: a run renews only its row in
  the narrow `course_sightings` table (which the sweep reads), so keep sighting data there
  and do not add an unconditional `UPDATE` of `courses`.
- **No affiliate links.** URLs are the catalogue's own, campaign parameters stripped.

## Sources

| Provider | Endpoint | Notes |
|---|---|---|
| `coursera` | `api.coursera.org/api/courses.v1` | About 27k. robots.txt disallows `/api/`; the owner accepted that (2027-01-01), so pages are large and paced. No level, no price; `workload` is free text, read only when it states one total |
| `mit-learn` | `api.learn.mit.edu/api/v1/courses/` | About 3k, mostly OpenCourseWare. Ask with `sortby=id`: the default order shuffles between pages and loses a quarter of the catalogue. No language (detected from the description) and only academic levels (not mapped) |
| `microsoft-learn` | `learn.microsoft.com/api/catalog/` | About 1k learning paths and instructor-led courses, plus a second read of certifications and exams for their links |

Stepik and Udemy are deliberately not sources (owner, 2027-01-01).

Adding one: an adapter returning `[]Course`, a line in `All`, its id and label in the web's
`COURSE_SOURCES`, a fixture in `testdata/` cut from a real
response, and a test. Check `-dry-run -source <name>` against the live endpoint.
