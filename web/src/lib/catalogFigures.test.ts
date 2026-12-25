import { describe, expect, it } from 'vitest';
import { CATALOG_FALLBACK, compactFigure } from './catalogFigures';

describe('compactFigure', () => {
  it('rounds a live count down, since "+" reads as "at least"', () => {
    expect(compactFigure(1_172_325, CATALOG_FALLBACK.companies)).toBe('1.1M+');
    expect(compactFigure(2_939_967, CATALOG_FALLBACK.jobs)).toBe('2.9M+');
  });

  it('uses the fallback for an unmeasured count, never a zero', () => {
    expect(compactFigure(null, CATALOG_FALLBACK.jobs)).toBe('8.2M+');
    expect(compactFigure(undefined, CATALOG_FALLBACK.companies)).toBe('1M+');
  });
});
