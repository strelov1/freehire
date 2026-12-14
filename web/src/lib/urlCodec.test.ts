import { describe, it, expect } from 'vitest';
import { inSync, type UrlCodec } from './urlCodec';

const codec: UrlCodec<{ q: string }> = {
  parse: (p) => ({ q: p.get('q') ?? '' }),
  serialize: (v) => new URLSearchParams(v.q ? { q: v.q } : {}),
};

describe('inSync', () => {
  it('ignores params the codec does not own', () => {
    const url = new URLSearchParams('q=go&utm_source=mcp&utm_medium=agent&page=2');
    expect(inSync(codec, url, { q: 'go' })).toBe(true);
  });

  it('sees a changed filter', () => {
    expect(inSync(codec, new URLSearchParams('q=rust&utm_source=mcp'), { q: 'go' })).toBe(false);
  });
});
