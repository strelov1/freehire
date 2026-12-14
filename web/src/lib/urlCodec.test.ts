import { describe, it, expect } from 'vitest';
import { inSync, type UrlCodec } from './urlCodec';

const codec: UrlCodec<{ q: string }> = {
  parse: (p) => ({ q: p.get('q') ?? '' }),
  serialize: (v) => new URLSearchParams(v.q ? { q: v.q } : {}),
};

describe('inSync', () => {
  it('ignores campaign tags', () => {
    const url = new URLSearchParams('q=go&utm_source=mcp&utm_medium=agent');
    expect(inSync(codec, url, { q: 'go' })).toBe(true);
  });

  it('sees a param the codec drops on serialize', () => {
    const lossy: UrlCodec<{ kind: string }> = {
      parse: (p) => ({ kind: p.get('kind') ?? '' }),
      serialize: () => new URLSearchParams(),
    };
    expect(inSync(lossy, new URLSearchParams('kind=ctf'), { kind: '' })).toBe(false);
  });

  it('sees a changed filter', () => {
    expect(inSync(codec, new URLSearchParams('q=rust&utm_source=mcp'), { q: 'go' })).toBe(false);
  });
});
