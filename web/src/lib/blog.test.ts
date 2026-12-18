import { describe, it, expect } from 'vitest';
import { slugFromPath, parseFrontmatter, selectPosts, type PostMeta } from './blog';

describe('slugFromPath', () => {
  it('derives the slug from the file basename without extension', () => {
    expect(slugFromPath('/src/posts/hello-world.svx')).toBe('hello-world');
  });

  it('handles a bare filename', () => {
    expect(slugFromPath('2026-01-01-launch.svx')).toBe('2026-01-01-launch');
  });
});

describe('parseFrontmatter', () => {
  const full = {
    title: 'Launch',
    date: '2026-01-15',
    summary: 'We shipped it.',
    type: 'article',
    tags: ['product', 'launch'],
    draft: false,
  };

  it('parses a well-formed post into the typed shape with slug from the path', () => {
    const post = parseFrontmatter(full, '/src/posts/launch.svx');
    expect(post).toEqual<PostMeta>({
      slug: 'launch',
      title: 'Launch',
      date: '2026-01-15',
      summary: 'We shipped it.',
      type: 'article',
      tags: ['product', 'launch'],
      draft: false,
    });
  });

  // YAML parses an unquoted `2026-01-15` as a timestamp; mdsvex serializes it to a
  // Date (in memory) or an ISO datetime string (in the production build). All must
  // normalize to the YYYY-MM-DD day. Regression: prod 500 "invalid date 2026-01-15T00:00:00.000Z".
  it.each([
    ['plain ISO string', '2026-01-15'],
    ['ISO datetime string', '2026-01-15T00:00:00.000Z'],
    ['Date object', new Date('2026-01-15T00:00:00.000Z')],
  ])('normalizes a %s date to YYYY-MM-DD', (_label, date) => {
    const post = parseFrontmatter({ ...full, date }, '/src/posts/launch.svx');
    expect(post.date).toBe('2026-01-15');
  });

  it('defaults type to changelog, tags to [], draft to false when omitted', () => {
    const post = parseFrontmatter({ title: 'Note', date: '2026-02-01', summary: 'Small fix.' }, '/src/posts/note.svx');
    expect(post.type).toBe('changelog');
    expect(post.tags).toEqual([]);
    expect(post.draft).toBe(false);
  });

  it.each(['title', 'date', 'summary'])('throws naming the file when %s is missing', (field) => {
    const raw = { ...full };
    Reflect.deleteProperty(raw as Record<string, unknown>, field);
    expect(() => parseFrontmatter(raw, '/src/posts/broken.svx')).toThrow(/broken\.svx/);
  });

  it('throws naming the file for a type outside the enum', () => {
    expect(() => parseFrontmatter({ ...full, type: 'news' }, '/src/posts/bad-type.svx')).toThrow(/bad-type\.svx/);
  });

  it.each(['Jan 15 2026', '2026-13-40', '2026/01/15', '15-01-2026'])(
    'throws naming the file for a non-ISO date %s',
    (date) => {
      expect(() => parseFrontmatter({ ...full, date }, '/src/posts/bad-date.svx')).toThrow(/bad-date\.svx/);
    },
  );

  it('throws naming the file when tags is present but not a list', () => {
    expect(() => parseFrontmatter({ ...full, tags: 'product' }, '/src/posts/bad-tags.svx')).toThrow(/bad-tags\.svx/);
  });

  it('reads an optional faq into trimmed question/answer pairs', () => {
    const faq = [
      { question: ' Is it free? ', answer: ' Yes. ' },
      { question: 'Do I need an account?', answer: 'No.' },
    ];
    const post = parseFrontmatter({ ...full, faq }, '/src/posts/launch.svx');
    expect(post.faq).toEqual([
      { question: 'Is it free?', answer: 'Yes.' },
      { question: 'Do I need an account?', answer: 'No.' },
    ]);
  });

  it('leaves faq absent when the frontmatter has none or an empty list', () => {
    expect(parseFrontmatter(full, '/src/posts/launch.svx').faq).toBeUndefined();
    expect(parseFrontmatter({ ...full, faq: [] }, '/src/posts/launch.svx').faq).toBeUndefined();
  });

  it.each([
    ['not a list', 'Is it free?'],
    ['an entry without an answer', [{ question: 'Is it free?' }]],
    ['an entry with a blank question', [{ question: '  ', answer: 'Yes.' }]],
    [
      'a repeated question',
      [
        { question: 'Is it free?', answer: 'Yes.' },
        { question: 'Is it free?', answer: 'Still yes.' },
      ],
    ],
  ])('throws naming the file for a faq that is %s', (_label, faq) => {
    expect(() => parseFrontmatter({ ...full, faq }, '/src/posts/bad-faq.svx')).toThrow(/bad-faq\.svx/);
  });
});

describe('selectPosts', () => {
  const posts: PostMeta[] = [
    { slug: 'a', title: 'A', date: '2026-01-01', summary: '', type: 'changelog', tags: [], draft: false },
    { slug: 'b', title: 'B', date: '2026-03-01', summary: '', type: 'article', tags: [], draft: false },
    { slug: 'c', title: 'C', date: '2026-02-01', summary: '', type: 'changelog', tags: [], draft: true },
  ];

  it('excludes drafts and sorts newest-first when includeDrafts is false', () => {
    const result = selectPosts(posts, { includeDrafts: false });
    expect(result.map((p) => p.slug)).toEqual(['b', 'a']);
  });

  it('includes drafts (still newest-first) when includeDrafts is true', () => {
    const result = selectPosts(posts, { includeDrafts: true });
    expect(result.map((p) => p.slug)).toEqual(['b', 'c', 'a']);
  });

  it('does not mutate the input array', () => {
    const snapshot = posts.map((p) => p.slug);
    selectPosts(posts, { includeDrafts: true });
    expect(posts.map((p) => p.slug)).toEqual(snapshot);
  });
});
