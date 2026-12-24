import { render, screen } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import JobRelated from './JobRelated.svelte';

vi.mock('$app/paths', () => ({ resolve: (p: string) => p, base: '', assets: '' }));

const copy = { public_slug: 'clerk-acme-1', location: 'Kazan', apply_url: 'https://acme.test/1', posted_at: null };

describe('JobRelated openings by location', () => {
  const props = { similar: [], copies: [copy], copiesTotal: 1000, slug: 'clerk-acme-1' };

  it('states an exact total as the number of openings', () => {
    render(JobRelated, { ...props, copiesTotalCapped: false });

    expect(screen.getByRole('heading', { name: 'Other locations (1000)' })).not.toBeNull();
    expect(screen.getByRole('link', { name: 'View all 1000 locations →' })).not.toBeNull();
  });

  // The API reads a huge group only so far, so the number is a floor and the full list
  // page does not hold every opening either.
  it('states a capped total as a lower bound and does not offer all of them', () => {
    render(JobRelated, { ...props, copiesTotalCapped: true });

    expect(screen.getByRole('heading', { name: 'Other locations (1000+)' })).not.toBeNull();
    expect(screen.getByRole('link', { name: 'View more locations →' })).not.toBeNull();
  });
});
