import { describe, expect, it } from 'vitest';
import { pinScope } from './feedScope';

describe('pinScope', () => {
  it('sets each scope param over the visitor value', () => {
    const p = pinScope(new URLSearchParams('source_type=aggregator&skills=go'), { source_type: 'ats,company' });
    expect(p.get('source_type')).toBe('ats,company');
    expect(p.get('skills')).toBe('go');
  });

  // An exclusion of the pinned values would empty the positive filter and widen the
  // feed past its scope; `_mode=and` over a comma-joined pin would match nothing.
  it("drops the visitor's exclusion and match mode for a pinned param only", () => {
    const p = pinScope(
      new URLSearchParams('source_type_exclude=ats,company&source_type_mode=and&skills=go,rust&skills_mode=and'),
      { source_type: 'ats,company' },
    );
    expect(p.has('source_type_exclude')).toBe(false);
    expect(p.has('source_type_mode')).toBe(false);
    expect(p.get('skills_mode')).toBe('and');
  });
});
