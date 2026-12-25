// The posting dates of utils.test.ts, run west of UTC, where a bare day read in the visitor's
// zone falls on the day before. A separate file because TZ is a per-process setting and vitest
// gives each file its own worker.
process.env.TZ = 'America/Los_Angeles'; // UTC-8 in winter

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { formatDate, formatDateOrAgo, formatDateTime } from './utils';

describe('posting dates west of UTC', () => {
  beforeEach(() => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date('2027-02-10T12:00:00Z'));
  });
  afterEach(() => vi.useRealTimers());

  // Many sources state only the day, which arrives as midnight UTC.
  it('prints a bare day as the day the source stated', () => {
    expect(formatDate('2027-01-27T00:00:00Z', 'en')).toBe('Jan 27, 2027');
    expect(formatDateOrAgo('2027-01-27T00:00:00Z', 'en')).toBe('Jan 27, 2027');
  });

  it('gives a bare day no clock time', () => {
    expect(formatDateTime('2027-01-27T00:00:00Z', 'en')).toBe('Jan 27, 2027');
  });

  // 02:00 UTC is 18:00 of the day before in Los Angeles, and there the reader is right.
  it('keeps an instant in the visitor zone', () => {
    expect(formatDate('2027-01-27T02:00:00Z', 'en')).toBe('Jan 26, 2027');
    expect(formatDateTime('2027-01-27T02:00:00Z', 'en')).toContain('6:00');
  });

  // The job page prints the edit beside the posting date and drops it when both labels agree.
  // "Posted Jan 27, updated Jan 26" would be the alternative.
  it('prints an edit inside the posting day as that day', () => {
    const day = '2027-01-27T00:00:00Z';
    expect(formatDateOrAgo('2027-01-27T02:00:00Z', 'en', 'short', day)).toBe('Jan 27, 2027');
    expect(formatDateOrAgo('2027-01-29T02:00:00Z', 'en', 'short', day)).toBe('Jan 28, 2027');
  });

  it('still reads a fresh edit inside the posting day as an age', () => {
    expect(formatDateOrAgo('2027-02-10T09:00:00Z', 'en', 'long', '2027-02-10T00:00:00Z')).toBe('3 hours ago');
  });

  it('leaves an edit alone when the posting carries a time', () => {
    expect(formatDateOrAgo('2027-01-27T02:00:00Z', 'en', 'short', '2027-01-27T01:00:00Z')).toBe('Jan 26, 2027');
  });
});
