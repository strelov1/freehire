import { describe, expect, it } from 'vitest';
import { COMPANY_FACETS, TALENT_FACETS } from './directoryFacets';
import { COMPANY_RAIL_GROUPS, TALENT_RAIL_GROUPS } from './filterSections';
import { FILTER_SEARCH_LIMIT, jobFilterSearchItems, matchFilterSearch, railFacetSearchItems } from './filterSearch';

describe('matchFilterSearch', () => {
  const items = jobFilterSearchItems({ openWithin: true });

  it('waits for two characters', () => {
    expect(matchFilterSearch(items, '')).toEqual([]);
    expect(matchFilterSearch(items, 'v')).toEqual([]);
  });

  it('finds a specialization by its label and by an alias', () => {
    const byLabel = matchFilterSearch(items, 'backend');
    expect(byLabel.some((h) => h.param === 'category' && h.value === 'backend' && h.group === 'Engineering')).toBe(
      true,
    );
    expect(
      matchFilterSearch(items, 'data engineer').some((h) => h.param === 'category' && h.value === 'data_engineering'),
    ).toBe(true);
  });

  it.each([
    ['Computer Networking', 'network_engineering'],
    ['Network Support', 'it_support'],
    ['Cloud Computing', 'devops'],
    ['Cybersecurity SOC Analyst', 'security'],
    ['Banking', 'financial_services'],
    ['Payments', 'financial_services'],
    ['Fintech', 'financial_services'],
    ['Cards', 'financial_services'],
    ['Wealth', 'financial_services'],
    ['Insurance', 'financial_services'],
  ])('finds the specialization for %s in the job filters', (query, category) => {
    expect(matchFilterSearch(items, query).some((hit) => hit.param === 'category' && hit.value === category)).toBe(
      true,
    );
  });

  it('reads a whole job title', () => {
    const hits = matchFilterSearch(items, 'Senior Accountant');
    expect(hits.some((h) => h.param === 'category' && h.value === 'finance')).toBe(true);
    expect(hits.some((h) => h.param === 'seniority' && h.value === 'senior')).toBe(true);
  });

  it('accepts the same typos as the facet picker', () => {
    expect(matchFilterSearch(items, 'sineor').some((h) => h.value === 'senior')).toBe(true);
    expect(matchFilterSearch(items, 'backedn').some((h) => h.value === 'backend')).toBe(true);
    expect(matchFilterSearch(items, 'javasript').some((h) => h.value === 'javascript')).toBe(true);
  });

  it('finds skills, visa, and a posted preset', () => {
    expect(matchFilterSearch(items, 'react').some((h) => h.param === 'skills' && h.value === 'react')).toBe(true);
    expect(matchFilterSearch(items, 'visa').some((h) => h.action === 'visa')).toBe(true);
    expect(matchFilterSearch(items, 'posted within 1 week').some((h) => h.action === 'posted:7')).toBe(true);
    expect(matchFilterSearch(items, 'open within 1 week').some((h) => h.action === 'open:7')).toBe(true);
  });

  it('caps the list and keeps ids unique', () => {
    expect(matchFilterSearch(items, 'en').length).toBeLessThanOrEqual(FILTER_SEARCH_LIMIT);
    const ids = items.map((hit) => hit.id);
    expect(new Set(ids).size).toBe(ids.length);
  });
});

describe('jobFilterSearchItems', () => {
  it('offers Hide viewed only to an eligible viewer, found by its aliases', () => {
    const enabled = jobFilterSearchItems({ hideSeen: true });
    expect(matchFilterSearch(enabled, 'viewed').some((h) => h.action === 'hide-seen')).toBe(true);
    expect(jobFilterSearchItems().some((h) => h.action === 'hide-seen')).toBe(false);
  });

  it('offers Your watchlist only when the personal filters are available', () => {
    expect(
      matchFilterSearch(jobFilterSearchItems({ watchlist: true }), 'watchlist').some((h) => h.action === 'watchlist'),
    ).toBe(true);
    expect(jobFilterSearchItems().some((h) => h.action === 'watchlist')).toBe(false);
    expect(
      jobFilterSearchItems({ watchlist: true, exclude: ['company_slug'] }).some((h) => h.action === 'watchlist'),
    ).toBe(false);
  });

  it('offers Hiring again only in an eligible Company pane, including former-employer aliases', () => {
    const enabled = jobFilterSearchItems({ formerEmployers: true });
    expect(matchFilterSearch(enabled, 'former employers').some((h) => h.action === 'former-employers')).toBe(true);
    expect(jobFilterSearchItems().some((h) => h.action === 'former-employers')).toBe(false);
    expect(
      jobFilterSearchItems({ formerEmployers: true, exclude: ['company_slug'] }).some(
        (h) => h.action === 'former-employers',
      ),
    ).toBe(false);
  });

  it('hides panes and params the modal is not showing', () => {
    expect(jobFilterSearchItems({ exclude: ['seniority'] }).some((h) => h.param === 'seniority')).toBe(false);
    expect(jobFilterSearchItems().some((h) => h.action?.startsWith('open:'))).toBe(false);
  });
});

describe('railFacetSearchItems', () => {
  it('searches company and talent facets through their rails', () => {
    const companies = railFacetSearchItems(COMPANY_FACETS, COMPANY_RAIL_GROUPS);
    expect(matchFilterSearch(companies, 'startup').some((h) => h.value === 'startup')).toBe(true);
    const talent = railFacetSearchItems(TALENT_FACETS, TALENT_RAIL_GROUPS, { skills: true });
    expect(matchFilterSearch(talent, 'react').some((h) => h.param === 'skills' && h.value === 'react')).toBe(true);
    expect(matchFilterSearch(talent, 'grade').some((h) => h.railKey === 'seniorities')).toBe(true);
  });
});
