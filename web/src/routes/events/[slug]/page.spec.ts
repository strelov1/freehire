import { render, screen } from '@testing-library/svelte';
import { expect, it, vi } from 'vitest';

import type { TechEvent } from '#lib/api.js';

import Page from './+page.svelte';
import type { PageData } from './$types';

vi.mock('$app/state', () => ({
  page: { data: { locale: 'en' }, url: new URL('http://localhost/events/alohai-a2aef898') },
}));

const event: TechEvent = {
  slug: 'alohai-a2aef898',
  kind: 'conference',
  title: 'AlohAI',
  url: 'https://alohai.dev',
  source: 'developers-events',
  starts_at: '2027-01-08T22:00:00Z',
  ends_at: null,
  format: 'in_person',
  location: 'Honolulu, Hawaii',
  city: 'Honolulu',
  country: 'us',
  registration_ends_at: null,
  cfp_ends_at: null,
  prize_usd: null,
  themes: ['ai', 'ai', 'developer'],
  participants: null,
  closed_at: null,
};

it('renders an event whose source repeats a theme', () => {
  render(Page, { props: { data: { event } as PageData } });
  expect(screen.getAllByText('ai')).toHaveLength(1);
  expect(screen.getByText('developer')).toBeTruthy();
});
