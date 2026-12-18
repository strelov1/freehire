// Pure blog helpers: post types + frontmatter validation + ordering. Kept free of
// `import.meta.glob` (that lives in blogPosts.ts) so this module runs under the
// plain-Node vitest config — same discipline as facetModel.ts. The /blog index,
// the post page, the sitemap, and the RSS feed all normalize posts through here,
// so draft-filtering and ordering can't drift.

import type { FaqItem } from './seo';

/** A post is either a short release note (`changelog`) or a long-form `article`.
 *  One feed, two tiers — see the blog-changelog design (D6). */
export type PostType = 'changelog' | 'article';

const POST_TYPES: readonly PostType[] = ['changelog', 'article'];

/** Typed, validated post frontmatter plus its file-derived slug. */
export type PostMeta = {
  slug: string;
  title: string;
  date: string; // ISO YYYY-MM-DD; lexicographically sortable
  summary: string;
  type: PostType;
  tags: string[];
  draft: boolean;
  /** Questions and answers shown under the post. The post page renders them and its
   *  FAQPage JSON-LD from this one list, so the structured data cannot disagree with the
   *  page. Absent when the frontmatter has no `faq`. */
  faq?: FaqItem[];
};

/** Derive the slug from a glob key like `/src/posts/hello-world.svx`. */
export function slugFromPath(filePath: string): string {
  const base = filePath.split('/').pop() ?? filePath;
  return base.replace(/\.svx$/, '');
}

function isPostType(value: unknown): value is PostType {
  return typeof value === 'string' && (POST_TYPES as readonly string[]).includes(value);
}

// A real ISO calendar date: the `YYYY-MM-DD` shape AND an actual day (rejects
// 2026-13-40). Round-tripping through Date and re-formatting catches overflow.
function isIsoDate(value: string): boolean {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(value)) return false;
  const d = new Date(`${value}T00:00:00Z`);
  return !Number.isNaN(d.getTime()) && d.toISOString().slice(0, 10) === value;
}

// Normalize the frontmatter `date` to a `YYYY-MM-DD` string. YAML parses an
// unquoted `2026-01-15` as a timestamp, which mdsvex surfaces as a Date (in dev)
// or an ISO datetime string like `2026-01-15T00:00:00.000Z` (in the production
// build); a quoted value stays a plain string. Accept all three, then validate
// the calendar day. Throws (naming the file) on a missing or unreal date.
function normalizeDate(value: unknown, filePath: string): string {
  let day: string;
  if (value instanceof Date) {
    if (Number.isNaN(value.getTime())) {
      throw new Error(`blog post ${filePath}: invalid date (unparseable)`);
    }
    day = value.toISOString().slice(0, 10);
  } else if (typeof value === 'string' && value.trim() !== '') {
    day = value.trim().slice(0, 10);
  } else {
    throw new Error(`blog post ${filePath}: missing or empty required field "date"`);
  }
  if (!isIsoDate(day)) {
    throw new Error(`blog post ${filePath}: invalid date "${String(value)}" (expected ISO YYYY-MM-DD)`);
  }
  return day;
}

// Read the optional `faq` list: each entry needs a non-empty `question` and `answer`, and no
// question may repeat (the page keys its list by question). Throws naming the file, like
// every other frontmatter field, so a malformed FAQ fails the build instead of the page.
function parseFaq(value: unknown, filePath: string): FaqItem[] {
  if (!Array.isArray(value)) {
    throw new Error(`blog post ${filePath}: faq must be a list`);
  }
  const seen = new Set<string>();
  return value.map((entry: unknown, index) => {
    const item = (entry ?? {}) as Record<string, unknown>;
    const question = typeof item.question === 'string' ? item.question.trim() : '';
    const answer = typeof item.answer === 'string' ? item.answer.trim() : '';
    if (question === '' || answer === '') {
      throw new Error(`blog post ${filePath}: faq entry ${index + 1} needs a question and an answer`);
    }
    if (seen.has(question)) {
      throw new Error(`blog post ${filePath}: faq question "${question}" appears twice`);
    }
    seen.add(question);
    return { question, answer };
  });
}

/** Validate and normalize one post's raw frontmatter into a `PostMeta`. Throws,
 *  naming the offending file, on a missing required field or an out-of-enum
 *  `type` — a loud build failure beats shipping a post with blank metadata. */
export function parseFrontmatter(raw: Record<string, unknown>, filePath: string): PostMeta {
  const required = (key: 'title' | 'summary'): string => {
    const value = raw[key];
    if (typeof value !== 'string' || value.trim() === '') {
      throw new Error(`blog post ${filePath}: missing or empty required field "${key}"`);
    }
    return value;
  };

  const date = normalizeDate(raw.date, filePath);

  let type: PostType = 'changelog';
  if (raw.type !== undefined) {
    if (!isPostType(raw.type)) {
      throw new Error(`blog post ${filePath}: invalid type "${String(raw.type)}" (expected ${POST_TYPES.join(' | ')})`);
    }
    type = raw.type;
  }

  if (raw.tags !== undefined && !Array.isArray(raw.tags)) {
    throw new Error(`blog post ${filePath}: tags must be a list`);
  }

  const meta: PostMeta = {
    slug: slugFromPath(filePath),
    title: required('title'),
    date,
    summary: required('summary'),
    type,
    tags: Array.isArray(raw.tags) ? raw.tags.map(String) : [],
    draft: raw.draft === true,
  };
  if (raw.faq !== undefined) {
    const faq = parseFaq(raw.faq, filePath);
    if (faq.length > 0) meta.faq = faq;
  }
  return meta;
}

/** Filter drafts (unless `includeDrafts`) and order newest-first. Non-mutating. */
export function selectPosts(posts: PostMeta[], { includeDrafts }: { includeDrafts: boolean }): PostMeta[] {
  return posts.filter((post) => includeDrafts || !post.draft).sort((a, b) => b.date.localeCompare(a.date));
}
