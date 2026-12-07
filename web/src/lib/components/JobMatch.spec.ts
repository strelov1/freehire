import { render, screen } from '@testing-library/svelte';
import { fireEvent } from '@testing-library/svelte';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { Job, JobMatchResult, MatchAnalysisResponse } from '#lib/types.js';
import JobMatch from './JobMatch.svelte';

// JobMatch pulls in SvelteKit runtime modules this test environment doesn't provide
// (no sveltekit() plugin in the `components` vitest project — see vitest.config.ts).
// None of their real behavior is under test here.
vi.mock('$app/state', () => ({ page: { url: new URL('http://localhost/jobs/rust-job') } }));
vi.mock('$app/paths', () => ({
  resolve: (path: string, params?: { slug: string }) =>
    params ? path.replace('[slug]', encodeURIComponent(params.slug)) : path,
}));
vi.mock('$app/navigation', () => ({ goto: vi.fn() }));

const { addSkill, removeSkill, avoidSkill, unavoidSkill, getJobMatch, getMatchAnalysis, syncProfileAlert } = vi.hoisted(
  () => ({
    addSkill: vi.fn(),
    removeSkill: vi.fn(),
    avoidSkill: vi.fn(),
    unavoidSkill: vi.fn(),
    getJobMatch: vi.fn(),
    // Nothing under this component fetches this any more — the page reads it once and
    // passes it down. Kept on the mocked `api` so a call would be RECORDED rather than
    // throwing, which is what lets the test below name it.
    getMatchAnalysis: vi.fn(),
    syncProfileAlert: vi.fn(),
  }),
);

const authState = vi.hoisted(() => ({ signedIn: true }));

const profileStoreMock = vi.hoisted(() => ({
  loaded: true,
  profile: { skills: ['go'], excluded_skills: [] as string[] },
  ensureLoaded: vi.fn(),
  addSkill,
  removeSkill,
  avoidSkill,
  unavoidSkill,
}));

vi.mock('#lib/profile.svelte.js', () => ({ profileStore: profileStoreMock }));
vi.mock('#lib/auth.svelte.js', () => ({ isAuthenticated: () => authState.signedIn }));
vi.mock('#lib/api.js', () => ({ api: { getJobMatch, getMatchAnalysis } }));
vi.mock('#lib/profileAlertSync.js', () => ({ syncProfileAlert }));

const job = { public_slug: 'rust-job', skills: ['rust'] } as Job;
// A job with more than one skill, so a guest view has something it could have summarised.
const twoSkillJob = { public_slug: 'rust-job', skills: ['rust', 'go'] } as Job;

const analysed: MatchAnalysisResponse = {
  has_cv: true,
  stale: false,
  analysis: {
    dimensions: [],
    requirement_match: [],
    hidden_signals: [],
    overall_score: 74,
    verdict: 'Good fit',
    strengths: [],
    gaps: [],
    recommendation: '',
    blockers: [],
  },
};

const matchResult: JobMatchResult = {
  total: 1,
  exact_count: 0,
  adjacent_count: 0,
  coverage_percent: 0,
  matched: [],
  adjacent: [],
  missing: ['rust'],
  blockers: [],
};

beforeEach(() => {
  authState.signedIn = true;
  profileStoreMock.profile = { skills: ['go'], excluded_skills: [] };
  addSkill.mockReset().mockResolvedValue(undefined);
  removeSkill.mockReset().mockResolvedValue(undefined);
  avoidSkill.mockReset().mockResolvedValue(undefined);
  unavoidSkill.mockReset().mockResolvedValue(undefined);
  getJobMatch.mockReset().mockResolvedValue(matchResult);
  getMatchAnalysis.mockReset().mockResolvedValue(null);
  syncProfileAlert.mockReset();
});

async function openClaimRow() {
  const chip = await screen.findByRole('button', { name: /rust/i });
  await fireEvent.click(chip);
}

describe('JobMatch', () => {
  it('links to the selected skill and returns focus to its chip on close', async () => {
    render(JobMatch, { props: { job, matchAnalysis: null } });
    const chip = await screen.findByRole('button', { name: /^rust$/i });
    await fireEvent.click(chip);

    expect(screen.getByRole('link', { name: 'About Rust' }).getAttribute('href')).toBe('/skills/rust');
    const close = screen.getByRole('button', { name: 'Close skill actions' });
    close.focus();
    await fireEvent.click(close);

    expect(screen.queryByRole('link', { name: 'About Rust' })).toBeNull();
    expect(chip.getAttribute('aria-expanded')).toBe('false');
    expect(document.activeElement).toBe(chip);
    expect(addSkill).not.toHaveBeenCalled();
    expect(avoidSkill).not.toHaveBeenCalled();
  });

  it('returns focus to the selected chip when Escape closes its actions', async () => {
    render(JobMatch, { props: { job, matchAnalysis: null } });
    const chip = await screen.findByRole('button', { name: /^rust$/i });
    await fireEvent.click(chip);
    const about = screen.getByRole('link', { name: 'About Rust' });
    about.focus();

    await fireEvent.keyDown(about, { key: 'Escape' });

    expect(chip.getAttribute('aria-expanded')).toBe('false');
    expect(document.activeElement).toBe(chip);
  });

  it('calls syncProfileAlert after claiming a missing skill', async () => {
    render(JobMatch, { props: { job, matchAnalysis: null } });
    await openClaimRow();

    await fireEvent.click(screen.getByRole('button', { name: /i have it/i }));

    expect(addSkill).toHaveBeenCalledWith('rust');
    expect(syncProfileAlert).toHaveBeenCalledTimes(1);
  });

  it('calls syncProfileAlert after avoiding a skill', async () => {
    render(JobMatch, { props: { job, matchAnalysis: null } });
    await openClaimRow();

    await fireEvent.click(screen.getByRole('button', { name: /^avoid$/i }));

    expect(avoidSkill).toHaveBeenCalledWith('rust');
    expect(syncProfileAlert).toHaveBeenCalledTimes(1);
  });

  it('calls syncProfileAlert after un-avoiding a skill', async () => {
    profileStoreMock.profile = { skills: ['go'], excluded_skills: ['rust'] };
    render(JobMatch, { props: { job, matchAnalysis: null } });
    await openClaimRow();

    await fireEvent.click(screen.getByRole('button', { name: /stop avoiding/i }));

    expect(unavoidSkill).toHaveBeenCalledWith('rust');
    expect(syncProfileAlert).toHaveBeenCalledTimes(1);
  });

  // The block no longer reads the analysis; the page does, once, for the CTA row and this
  // block together. So the only thing left for this component to get wrong is failing to
  // hand it on — which renders a sidebar that silently never reports a cached verdict.
  it('hands the page-supplied analysis to the summary block', async () => {
    render(JobMatch, { props: { job, matchAnalysis: analysed } });

    expect(await screen.findByText('74%')).toBeTruthy();
    expect(screen.getByText('Good fit')).toBeTruthy();
  });

  // A REGRESSION GUARD, not a driver: it is already green, because the button this branch
  // existed to show a guest left in the same change. What it pins is that the branch stays
  // gone — re-adding the summary block here would show a guest the card belonging to
  // whoever the page last read an analysis for.
  it('renders no fit-analysis section for a guest', () => {
    authState.signedIn = false;
    render(JobMatch, { props: { job: twoSkillJob, matchAnalysis: analysed } });

    expect(screen.queryByLabelText(/fit analysis/i)).toBeNull();
    expect(screen.queryByText('74%')).toBeNull();
  });

  // freehire#4605: the server leaves a skill that is not a personal competency out of the
  // match, so a job whose only skills are those answers total 0. That is "nothing to
  // compare", and must read as the existing insufficient-data line, never as "0 of 0 skills".
  it('shows the insufficient-data line when the match has nothing comparable', async () => {
    getJobMatch.mockResolvedValue({ ...matchResult, total: 0, missing: [] });
    render(JobMatch, { props: { job: { public_slug: 'vendor-job', skills: ['openai'] } as Job, matchAnalysis: null } });

    expect(await screen.findByText('Not enough data to compare this job to your profile.')).toBeTruthy();
    expect(screen.queryByText(/0 of 0 skills/)).toBeNull();
    expect(screen.queryByText('0%')).toBeNull();
  });

  // freehire#4605: the server leaves a skill that is not a personal competency out of the
  // match, so a job whose only skills are those answers total 0. The server is the source of
  // truth for what is comparable, and total 0 is its "nothing to compare": that must read
  // as the existing insufficient-data line, never as "0% / 0 of 0 skills".
  it('shows the insufficient-data line when the server reports nothing comparable', async () => {
    getJobMatch.mockResolvedValue({ ...matchResult, total: 0, missing: [] });
    render(JobMatch, { props: { job: { public_slug: 'vendor-job', skills: ['openai'] } as Job, matchAnalysis: null } });

    expect(await screen.findByText('Not enough data to compare this job to your profile.')).toBeTruthy();
    expect(screen.queryByText(/0 of 0 skills/)).toBeNull();
    expect(screen.queryByText('0%')).toBeNull();
  });

  it('calls syncProfileAlert again after undoing a claim', async () => {
    render(JobMatch, { props: { job, matchAnalysis: null } });
    await openClaimRow();
    await fireEvent.click(screen.getByRole('button', { name: /i have it/i }));
    expect(syncProfileAlert).toHaveBeenCalledTimes(1);

    await fireEvent.click(await screen.findByRole('button', { name: /undo/i }));

    expect(removeSkill).toHaveBeenCalledWith('rust');
    expect(syncProfileAlert).toHaveBeenCalledTimes(2);
  });
});
