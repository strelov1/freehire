import { describe, it, expect } from 'vitest';
import { inSync, type UrlCodec } from './urlCodec';

const codec: UrlCodec<{ q: string; tags: string[] }> = {
  parse: (p) => ({ q: p.get('q') ?? '', tags: p.getAll('tag').flatMap((t) => t.split(',')) }),
  serialize: (v) => {
    const p = new URLSearchParams();
    if (v.q) p.set('q', v.q);
    for (const t of v.tags) p.append('tag', t);
    return p;
  },
};

describe('inSync', () => {
  it('ignores what the codec does not read', () => {
    const url = new URLSearchParams('q=go&utm_source=mcp&utm_medium=agent&page=3');
    expect(inSync(codec, url, { q: 'go', tags: [] })).toBe(true);
  });

  it('ignores how the URL spells the same filters', () => {
    const url = new URLSearchParams('tag=a,b&q=go');
    expect(inSync(codec, url, { tags: ['a', 'b'], q: 'go' })).toBe(true);
  });

  it('sees a filter the codec drops on serialize', () => {
    const lossy: UrlCodec<{ kind: string[] }> = {
      parse: (p) => ({ kind: p.getAll('kind') }),
      serialize: () => new URLSearchParams(),
    };
    expect(inSync(lossy, new URLSearchParams('kind=ctf'), { kind: [] })).toBe(false);
  });

  it('sees a changed filter', () => {
    expect(inSync(codec, new URLSearchParams('q=rust'), { q: 'go', tags: [] })).toBe(false);
  });
});
