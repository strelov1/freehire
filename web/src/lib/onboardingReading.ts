// The onboarding's wait while a CV (or a phrase) is read, as a checklist that ticks
// through the real work. Reading a CV takes a model call (seconds, not milliseconds), so
// the steps advance on a timer while the request runs — but the last one completes only
// when the answer arrives, and nothing is added after it. Pure, so the timing is tested.

import { sourceLabel } from './sourceLabels';
import type { SourceEntry } from './types';

export type ReadKind = 'pdf' | 'text' | 'phrase';

/** The step the platforms scroll through. */
export const SCAN_STEP = 'Scanning sources';

const STEPS: Record<ReadKind, string[]> = {
  pdf: [
    'Reading your PDF',
    'Finding your skills and level',
    'Working out your experience',
    SCAN_STEP,
    'Ranking jobs for you',
  ],
  text: [
    'Reading your CV',
    'Finding your skills and level',
    'Working out your experience',
    SCAN_STEP,
    'Ranking jobs for you',
  ],
  phrase: ['Understanding what you want', SCAN_STEP, 'Ranking jobs for you'],
};

/** When each step but the last completes, in ms since the read started. Sized to the CV
 *  read's real latency (half the reads answer within ~10 s, nine in ten within ~18 s), so
 *  the last step is usually reached just before the answer. */
const DONE_AT: Record<ReadKind, number[]> = {
  pdf: [1500, 4500, 8000, 11500],
  text: [800, 4000, 7500, 11000],
  phrase: [1500, 4000],
};

export function readingSteps(kind: ReadKind): string[] {
  return STEPS[kind];
}

/** The index of the step in progress; the step count once everything is done. Without the
 *  answer the last step never completes, however long the read takes. */
export function currentStep(kind: ReadKind, elapsedMs: number, answered: boolean): number {
  if (answered) return STEPS[kind].length;
  return DONE_AT[kind].filter((t) => elapsedMs >= t).length;
}

/** How far the source scan has got, 0..1: from the step before it completing to its own. */
export function scanProgress(kind: ReadKind, elapsedMs: number, answered: boolean): number {
  const i = STEPS[kind].indexOf(SCAN_STEP);
  const end = DONE_AT[kind][i] ?? 0;
  const start = DONE_AT[kind][i - 1] ?? 0;
  if (answered || elapsedMs >= end) return 1;
  return Math.max(0, (elapsedMs - start) / (end - start));
}

/** How long the read is shown once it lands, before the results replace it. */
export const REVEAL_MS = 1000;

export interface Platform {
  key: string;
  label: string;
  /** Open jobs the source holds, as `/jobs?source=<key>` shows them. */
  jobs: number;
}

/** The ATS platforms holding the most jobs, from the published per-source snapshot. A
 *  source whose count was not measured is left out, never shown as zero. */
export function topPlatforms(sources: SourceEntry[], n = 8): Platform[] {
  return sources
    .filter((s) => s.kind === 'ats' && (s.jobs?.browsable ?? 0) > 0)
    .map((s) => ({ key: s.source, label: sourceLabel(s.source), jobs: s.jobs?.browsable ?? 0 }))
    .sort((a, b) => b.jobs - a.jobs)
    .slice(0, n);
}

const compact = new Intl.NumberFormat('en', { notation: 'compact', maximumFractionDigits: 1 });

/** 1.2M, 808K, 950. */
export function compactCount(n: number): string {
  return compact.format(n);
}

/** Elapsed time as m:ss. */
export function elapsedLabel(ms: number): string {
  const s = Math.floor(ms / 1000);
  return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}`;
}
