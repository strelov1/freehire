import { describe, expect, it } from 'vitest';

import {
  compactCount,
  currentStep,
  elapsedLabel,
  readingSteps,
  scanProgress,
  SCAN_STEP,
  topPlatforms,
} from './onboardingReading';
import type { SourceEntry } from './types';

describe('currentStep', () => {
  it('advances on the timer while the read runs', () => {
    expect(currentStep('pdf', 0, false)).toBe(0);
    expect(currentStep('pdf', 800, false)).toBe(1);
    expect(currentStep('pdf', 4000, false)).toBe(3);
  });

  it('completes reading and finding skills once the dictionary half is in', () => {
    expect(readingSteps('pdf')[1]).toBe('Finding your skills and level');
    expect(currentStep('pdf', 300, false, true)).toBe(2);
    expect(currentStep('text', 0, false, true)).toBe(2);
    expect(currentStep('pdf', 4000, false, true)).toBe(3);
    expect(currentStep('phrase', 0, false, true)).toBe(0);
  });

  it('never completes the last step without the answer', () => {
    const last = readingSteps('pdf').length - 1;
    expect(currentStep('pdf', 60_000, false)).toBe(last);
  });

  it('completes every step the moment the answer arrives', () => {
    expect(currentStep('pdf', 2000, true)).toBe(readingSteps('pdf').length);
    expect(currentStep('phrase', 0, true)).toBe(3);
  });
});

describe('scanProgress', () => {
  it('runs from the step before the scan completing to the scan completing', () => {
    expect(readingSteps('pdf')[3]).toBe(SCAN_STEP);
    expect(scanProgress('pdf', 3500, false)).toBe(0);
    expect(scanProgress('pdf', 4250, false)).toBe(0.5);
    expect(scanProgress('pdf', 5000, false)).toBe(1);
    expect(scanProgress('phrase', 0, false)).toBe(0);
    expect(scanProgress('pdf', 100, true)).toBe(1);
  });
});

describe('topPlatforms', () => {
  const entry = (source: string, kind: string, browsable: number | null) =>
    ({ source, kind, jobs: browsable == null ? null : { open: 1, browsable } }) as unknown as SourceEntry;

  it('keeps the measured ATS platforms, largest first', () => {
    const got = topPlatforms(
      [
        entry('greenhouse', 'ats', 168_000),
        entry('workday', 'ats', 808_000),
        entry('linkedin', 'aggregator', 900_000),
        entry('lever', 'ats', null),
        entry('smartrecruiters', 'ats', 304_000),
      ],
      2,
    );
    expect(got).toEqual([
      { key: 'workday', label: 'Workday', jobs: 808_000 },
      { key: 'smartrecruiters', label: 'SmartRecruiters', jobs: 304_000 },
    ]);
  });
});

describe('labels', () => {
  it('shortens counts and formats the elapsed time', () => {
    expect(compactCount(1_234_567)).toBe('1.2M');
    expect(compactCount(808_000)).toBe('808K');
    expect(elapsedLabel(7_400)).toBe('0:07');
    expect(elapsedLabel(65_000)).toBe('1:05');
  });
});
