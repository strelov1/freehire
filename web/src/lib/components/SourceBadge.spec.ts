import { render, screen, cleanup } from '@testing-library/svelte';
import { afterEach, expect, it } from 'vitest';
import SourceBadge from './SourceBadge.svelte';

afterEach(cleanup);

it.each([
  ['greenhouse', 'ats', 'Greenhouse', 'ATS'],
  ['whatjobs-uk', 'aggregator', 'WhatJobs', 'Aggregator'],
  ['apple', 'company', 'Apple', 'Company'],
  ['telegram', 'social', 'Telegram', 'Community'],
])('shows the brand and supplied category for %s', (source, sourceType, brand, kind) => {
  render(SourceBadge, { source, sourceType });
  expect(screen.getByText(brand)).toBeTruthy();
  expect(screen.getByText(kind)).toBeTruthy();
});

it('keeps an unknown source visible without guessing its category', () => {
  render(SourceBadge, { source: 'new-board' });
  expect(screen.getByText('New Board')).toBeTruthy();
  expect(screen.queryByText('ATS')).toBeNull();
});
