import { render, screen } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';

vi.mock('$app/state', () => ({ page: { url: new URL('https://freehire.me/blog/a-guide') } }));
vi.mock('$app/paths', () => ({ resolve: (path: string) => path, base: '', assets: '' }));

import type { PostMeta } from '#lib/blog.js';
import Body from '../../../../vitest-stubs/EmptyComponent.svelte';
import Page from './+page.svelte';
import type { PageData } from './$types';

// A post's FAQ is one frontmatter list feeding two outputs: the questions under the body and
// the FAQPage object in the page's JSON-LD. These pin that both read that list, and that a
// post without one keeps the single Article object it always had.
const meta: PostMeta = {
  slug: 'a-guide',
  title: 'A guide',
  date: '2026-12-18',
  summary: 'What the guide answers.',
  type: 'article',
  tags: ['guide'],
  draft: false,
};

const faq = [
  { question: 'Is it free?', answer: 'Yes, and it needs no account.' },
  { question: 'Can a tool be sure?', answer: 'No, it can only see how a posting behaves.' },
];

function renderPost(post: PostMeta) {
  return render(Page, { props: { data: { meta: post, component: Body } as unknown as PageData } });
}

// The structured data the page put in <head>, parsed. Exactly one script: a second one would
// mean two sources describing the same page.
function jsonLd(): unknown {
  const scripts = document.head.querySelectorAll('script[type="application/ld+json"]');
  expect(scripts).toHaveLength(1);
  return JSON.parse(scripts[0]?.textContent ?? '');
}

describe('/blog/[slug]', () => {
  it('shows the FAQ under the post and describes the same questions as an FAQPage', () => {
    renderPost({ ...meta, faq });

    expect(screen.getByRole('heading', { level: 2, name: 'Questions people ask' })).toBeTruthy();
    for (const item of faq) {
      expect(screen.getByRole('heading', { level: 3, name: item.question })).toBeTruthy();
      expect(screen.getByText(item.answer)).toBeTruthy();
    }

    const [article, faqPage] = jsonLd() as Record<string, unknown>[];
    expect(article).toMatchObject({ '@type': 'Article', headline: 'A guide' });
    expect(faqPage).toEqual({
      '@context': 'https://schema.org',
      '@type': 'FAQPage',
      mainEntity: faq.map((item) => ({
        '@type': 'Question',
        name: item.question,
        acceptedAnswer: { '@type': 'Answer', text: item.answer },
      })),
    });
  });

  it('keeps a post without an FAQ to one Article object and no questions section', () => {
    renderPost(meta);

    expect(screen.queryByRole('heading', { name: 'Questions people ask' })).toBeNull();
    expect(jsonLd()).toMatchObject({ '@type': 'Article', url: 'https://freehire.me/blog/a-guide' });
  });
});
