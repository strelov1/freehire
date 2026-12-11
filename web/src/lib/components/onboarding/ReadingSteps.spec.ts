import { render, screen } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const motion = vi.hoisted(() => ({ reduced: false }));
vi.mock('svelte/motion', () => ({
  prefersReducedMotion: {
    get current() {
      return motion.reduced;
    },
  },
}));

import ReadingSteps from './ReadingSteps.svelte';

const platforms = [
  { key: 'workday', label: 'Workday', jobs: 808_000 },
  { key: 'greenhouse', label: 'Greenhouse', jobs: 168_000 },
];
const props = { kind: 'pdf' as const, answered: false, parse: null, totalJobs: 9_000_000, platforms };

beforeEach(() => vi.useFakeTimers());
afterEach(() => {
  vi.useRealTimers();
  motion.reduced = false;
});

describe('ReadingSteps', () => {
  it('keeps the finished scan and its full count once the next step starts', async () => {
    render(ReadingSteps, props);
    await vi.advanceTimersByTimeAsync(12_000);
    expect(screen.getByText('9,000,000 of 9,000,000 open jobs scanned')).toBeTruthy();
    expect(screen.getByText('Workday')).toBeTruthy();
  });

  it('with reduced motion, shows the platforms at once and the count only when it is true', async () => {
    motion.reduced = true;
    render(ReadingSteps, props);
    await vi.advanceTimersByTimeAsync(4_000);
    expect(screen.getByText('Greenhouse')).toBeTruthy();
    expect(screen.getByText('0 of 9,000,000 open jobs scanned')).toBeTruthy();
    await vi.advanceTimersByTimeAsync(1_000);
    expect(screen.getByText('9,000,000 of 9,000,000 open jobs scanned')).toBeTruthy();
  });

  it('shows the skills and level from the dictionary read before the full read lands', async () => {
    const quick = { skills: ['go', 'kubernetes'], categories: ['backend'], seniority: 'senior', report: {} };
    render(ReadingSteps, { ...props, quick } as never);
    await vi.advanceTimersByTimeAsync(100);
    expect(screen.getByText('go')).toBeTruthy();
    expect(screen.getByText('Senior · Backend')).toBeTruthy();
    // Its steps are done although the timer has not reached them.
    expect(screen.getAllByLabelText('Done')).toHaveLength(2);
    expect(screen.queryByText(/^Hi /)).toBeNull();
  });
});
