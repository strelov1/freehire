import { describe, expect, it } from 'vitest';
import { CATEGORY_OPTIONS } from './facets';
import { rankRoleMatches } from './roleSearch';
import { SPECIALIZATION_ALIASES } from './specializationAliases';

const rank = (query: string, reading?: { category?: string; seniority?: string }) =>
  rankRoleMatches(CATEGORY_OPTIONS, query, SPECIALIZATION_ALIASES, reading).map((o) => o.value);

describe('rankRoleMatches', () => {
  it('leads with the specialization the title dictionary reads', () => {
    expect(rank('Senior Product Manager')).toEqual([]);
    expect(rank('Senior Product Manager', { category: 'product', seniority: 'senior' })).toEqual(['product']);
    expect(rank('Senior SOC Analyst', { category: 'security', seniority: 'senior' })[0]).toBe('security');
  });

  it('drops a typo-only match beside a real one', () => {
    expect(rank('Product Lead', { category: 'product' })).toEqual(['product']);
    const productManager = rank('Product Manager');
    expect(productManager[0]).toBe('product');
    for (const typo of ['project_management', 'manufacturing', 'retail', 'marketing', 'industrial_engineering']) {
      expect(productManager).not.toContain(typo);
    }
  });

  it('offers no typo match on a short word', () => {
    expect(rank('CPO')).toEqual([]);
  });

  it('keeps a typo match when its short words are spelled', () => {
    expect(rank('data enginer')).toContain('data_engineering');
  });

  it('lists every option for an empty query', () => {
    expect(rank('  ')).toHaveLength(CATEGORY_OPTIONS.length);
  });
});
