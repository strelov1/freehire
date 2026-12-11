import { describe, expect, it } from 'vitest';

import { challengeTips, MAX_TIPS } from './onboardingChallenge';
import { JOB_CHALLENGE_OPTIONS } from './surveyOptions';

describe('challengeTips', () => {
  it('answers getting replies with tailoring, form filling, referrals and tracking', () => {
    expect(challengeTips(['recruiter_contact']).map((t) => t.title)).toEqual([
      'A CV for each job',
      'Forms filled in for you',
      'Anonymous employee referrals',
      'Track every application',
    ]);
  });

  it('sends visa sponsorship to the filter and the register companies', () => {
    const tips = challengeTips(['visa_sponsorship']);
    expect(tips.map((t) => t.href)).toEqual(['/jobs?visa_sponsorship=true', '/collections/visa-sponsors']);
  });

  it('shows a tip shared by two answers once', () => {
    const titles = challengeTips(['remote_flexible', 'working_abroad']).map((t) => t.title);
    expect(new Set(titles).size).toBe(titles.length);
  });

  it('has tips for every answer', () => {
    for (const { value } of JOB_CHALLENGE_OPTIONS) {
      expect(challengeTips([value]).length).toBeGreaterThan(0);
    }
  });

  it(`shows at most ${MAX_TIPS}`, () => {
    expect(challengeTips(['recruiter_contact', 'technical_interviews', 'visa_sponsorship'])).toHaveLength(MAX_TIPS);
  });

  it('shows nothing before an answer', () => {
    expect(challengeTips([])).toEqual([]);
  });
});
