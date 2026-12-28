import { describe, expect, it } from 'vitest';
import { withValue } from './values';

describe('withValue', () => {
  it('adds a value at the end and takes it out', () => {
    expect(withValue(['go'], 'sql', true)).toEqual(['go', 'sql']);
    expect(withValue(['go', 'sql'], 'go', false)).toEqual(['sql']);
  });

  it('leaves a list that is that way already', () => {
    expect(withValue(['go'], 'go', true)).toEqual(['go']);
    expect(withValue(['go'], 'sql', false)).toEqual(['go']);
  });
});
