// The posting line of a job, read west of UTC, where a day stated without a time falls on the
// day before. A separate file because TZ is a per-process setting and vitest gives each file
// its own worker.
process.env.TZ = 'America/Los_Angeles'; // UTC-8 in winter

import { render } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { Job } from '#lib/types.js';
import { formatDate, formatDateTime } from '#lib/utils.js';
import JobPostingMeta from './JobPostingMeta.svelte';

vi.mock('$app/state', () => ({ page: { data: { locale: 'en' } } }));

/** What the line says: [label, tooltip] of each date on it. */
function dates(posted_at: string, updated_at: string) {
  const job = { posted_at, updated_at } as Job;
  const { container } = render(JobPostingMeta, { job, className: 'flex' });
  return [...container.querySelectorAll('time')].map((time) => [
    time.textContent,
    time.closest('[title]')?.getAttribute('title'),
  ]);
}

describe('JobPostingMeta west of UTC', () => {
  beforeEach(() => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date('2027-02-10T12:00:00Z'));
  });
  afterEach(() => vi.useRealTimers());

  // Many sources state only the day, which arrives as midnight UTC. 02:00 UTC is 18:00 of the
  // day before in Los Angeles: beside the stated day, that edit would read as older than the job.
  it('prints a posting day as stated, without a clock time, and drops an edit of that day', () => {
    expect(dates('2027-01-27T00:00:00Z', '2027-01-27T02:00:00Z')).toEqual([['Jan 27, 2027', 'Posted Jan 27, 2027']]);
  });

  it('keeps a later edit in the visitor zone', () => {
    expect(dates('2027-01-27T00:00:00Z', '2027-01-29T02:00:00Z')).toEqual([
      ['Jan 27, 2027', 'Posted Jan 27, 2027'],
      ['Jan 28, 2027', 'Updated Jan 28, 2027, 06:00 PM'],
    ]);
  });

  it('keeps a posting date with a time in the visitor zone', () => {
    expect(dates('2027-01-27T01:00:00Z', '2027-01-27T09:00:00Z')).toEqual([
      ['Jan 26, 2027', 'Posted Jan 26, 2027, 05:00 PM'],
      ['Jan 27, 2027', 'Updated Jan 27, 2027, 01:00 AM'],
    ]);
  });

  it('still reads today as an age', () => {
    expect(dates('2027-02-10T00:00:00Z', '2027-02-10T09:00:00Z').map(([label]) => label)).toEqual([
      '12 hr. ago',
      '3 hr. ago',
    ]);
  });

  // The API cuts every time to whole seconds, so a message or an invite can carry this stamp too.
  it('leaves a midnight stamp that is not a posting date an instant', () => {
    expect(formatDate('2027-01-27T00:00:00Z', 'en')).toBe('Jan 26, 2027');
    expect(formatDateTime('2027-01-27T00:00:00Z', 'en')).toBe('Jan 26, 2027, 04:00 PM');
  });
});
