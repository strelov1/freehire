import { describe, expect, it } from 'vitest';
import { PINNED_SOURCES, jobsApiVariant } from './jobsApiVariants';

describe('jobsApiVariant', () => {
  it('returns the plain page for no value and for one it does not know', () => {
    expect(jobsApiVariant(null)).toBeNull();
    expect(jobsApiVariant('')).toBeNull();
    expect(jobsApiVariant('monster')).toBeNull();
    // An inherited key is not a variant.
    expect(jobsApiVariant('toString')).toBeNull();
  });

  it('gives each ad group its own headline and demo request', () => {
    const ats = jobsApiVariant('ats');
    expect(ats?.headline).toContain('Workday');
    expect(ats?.playground).toMatchObject({ sourceType: 'ats', source: 'workday' });
    expect(jobsApiVariant('linkedin')?.headline).toBe('A jobs API without a partner programme.');
  });

  it('writes no figure into the copy, which must come from the snapshot', () => {
    for (const v of ['indeed', 'linkedin', 'ats', 'google', 'glassdoor']) {
      const variant = jobsApiVariant(v);
      expect(variant).not.toBeNull();
      expect(`${variant?.headline} ${variant?.lead}`).not.toMatch(/\d/);
    }
  });

  it('lists every pinned source once, so the loader can measure them below the top', () => {
    expect(PINNED_SOURCES).toContain('lever');
    expect(new Set(PINNED_SOURCES).size).toBe(PINNED_SOURCES.length);
  });
});
