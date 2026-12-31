import { fireEvent, render, screen } from '@testing-library/svelte';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { markAppliedToCompany } from '#lib/appliedCompanies.svelte.js';
import type { Job } from '#lib/types.js';
import { resetUserStores } from '#lib/userResource.svelte.js';
import { viewedJobs } from '#lib/viewedJobs.svelte.js';
import JobRow from './JobRow.svelte';

const session = vi.hoisted(() => ({ signedIn: true }));
const { track } = vi.hoisted(() => ({ track: vi.fn() }));
vi.mock('$app/env', () => ({ browser: true }));
vi.mock('$app/state', () => ({ page: { data: {}, url: new URL('http://localhost/jobs'), state: {} } }));
vi.mock('$app/navigation', () => ({ goto: vi.fn() }));
vi.mock('$app/paths', () => ({
  resolve: (p: string, params?: Record<string, string>) => p.replace('[slug]', params?.slug ?? ''),
  base: '',
  assets: '',
}));
vi.mock('#lib/auth.svelte.js', () => ({
  isAuthenticated: () => session.signedIn,
  currentUser: () => (session.signedIn ? { id: 7 } : null),
}));
vi.mock('#lib/analytics.js', () => ({ track }));
vi.mock('#lib/api.js', () => ({
  ApiError: class extends Error {},
  api: { listSavedSlugs: async () => [], listAppliedCompanySlugs: async () => [], getProfile: async () => null },
}));

const job: Job = {
  public_slug: 'acme-job',
  source: 'greenhouse',
  manually_added: false,
  external_id: '1',
  url: 'https://example.test/posting',
  title: 'Engineer',
  company: 'Acme',
  company_slug: 'acme',
  location: '',
  description: '',
  countries: [],
  regions: [],
  cities: [],
  metros: [],
  skills: [],
  collections: [],
  perks: [],
  engagement: [],
  enrichment: {},
  enrichment_version: 0,
  view_count: 0,
  applied_count: 0,
  upvote_count: 0,
  downvote_count: 0,
  my_vote: 0,
};
const closed = '2026-10-01T00:00:00Z';

beforeEach(() => {
  session.signedIn = true;
  resetUserStores();
  track.mockClear();
});

const apply = () =>
  screen.queryByRole('link', { name: /^Apply to / }) ?? screen.queryByRole('button', { name: /^Apply/ });

// The direct-apply shortcut on a card (freehire#2755).
describe('JobRow Apply shortcut', () => {
  it('leads to the outbound apply URL, falling back to the posting URL', () => {
    const view = render(JobRow, { job: { ...job, apply_url: 'https://example.test/apply' } });
    expect(apply()?.getAttribute('href')).toBe('https://example.test/apply');
    view.unmount();
    render(JobRow, { job });
    expect(apply()?.getAttribute('href')).toBe('https://example.test/posting');
  });

  // A closed posting takes no applications, on any surface that lists it.
  it.each([
    ['no link to apply through', { url: '' }],
    ['a closed posting', { closed_at: closed }],
    ['a closed vacancy published here', { url: '', direct_apply: true, closed_at: closed }],
  ])('is absent for %s', (_, over) => {
    render(JobRow, { job: { ...job, ...over } });
    expect(apply()).toBeNull();
  });

  it('sends a vacancy taking applications on freehire to its own page, not outside', () => {
    render(JobRow, { job: { ...job, url: '', direct_apply: true } });
    const link = screen.getByRole('link', { name: 'Apply to Engineer' });
    expect(link.getAttribute('href')).toBe('/jobs/acme-job');
    expect(link.getAttribute('target')).toBeNull();
  });

  it.each([{}, { url: '', direct_apply: true }])('never renders on the compact card (%o)', (over) => {
    render(JobRow, { job: { ...job, ...over }, compact: true });
    expect(apply()).toBeNull();
  });

  it('is outline, never the brand-green primary', () => {
    render(JobRow, { job });
    expect(apply()?.classList.contains('border')).toBe(true);
    expect(apply()?.classList.contains('bg-brand')).toBe(false);
  });

  it('carries the same link hygiene as the job page apply link', () => {
    render(JobRow, { job });
    expect(apply()?.getAttribute('target')).toBe('_blank');
    expect(apply()?.getAttribute('rel')).toBe('nofollow noopener noreferrer');
  });

  it('fires the same apply-intent event the job page fires', async () => {
    render(JobRow, { job });
    await fireEvent.click(apply() as Element);
    expect(track).toHaveBeenCalledExactlyOnceWith('job_apply', { slug: 'acme-job', source: 'greenhouse' });
  });

  it('sits beside the card link, not inside it', () => {
    render(JobRow, { job });
    const cardLink = screen.getByRole('link', { name: 'Engineer at Acme' });
    expect(cardLink.contains(apply())).toBe(false);
  });

  // A phone has no hover, so without `pointer-coarse` the button is invisible to touch.
  it.each([{}, { url: '', direct_apply: true }])('hover-reveals, and stays visible on touch (%o)', (over) => {
    render(JobRow, { job: { ...job, ...over } });
    const classes = [...(apply()?.classList ?? [])];
    for (const cls of [
      'opacity-0',
      'focus-visible:opacity-100',
      'group-hover:opacity-100',
      'pointer-coarse:opacity-100',
    ]) {
      expect(classes).toContain(cls);
    }
  });

  // A feed holds twenty "Apply" buttons; a name without the job is twenty identical
  // entries in a screen reader's control list.
  it("names the job and says it opens the employer's site", () => {
    render(JobRow, { job });
    expect(apply()?.getAttribute('aria-label')).toBe("Apply to Engineer on the employer's site (opens in a new tab)");
  });

  // Signed out, the button opens a choice rather than sending the visitor straight out. The
  // live region is mounted before anything is said into it, so the choice gets announced.
  it('offers a signed-out reader the choices and announces them', async () => {
    session.signedIn = false;
    const { container } = render(JobRow, { job });
    const region = container.querySelector('[aria-live="polite"][aria-atomic="true"]');
    expect(region?.classList.contains('sr-only')).toBe(true);
    expect(region?.textContent?.trim()).toBe('');

    await fireEvent.click(screen.getByRole('button', { name: 'Choose how to apply to Engineer' }));

    expect(track).toHaveBeenCalledWith('signin_gate_view', { slug: 'acme-job' });
    expect(region?.isConnected).toBe(true);
    expect(region?.textContent?.trim()).toBe(
      'Choose how to apply to Engineer: sign in, sign up, or continue without signing in.',
    );
  });
});

describe('JobRow card', () => {
  it('dims a viewed card no further than 90%, which keeps muted text above 4.5:1', () => {
    viewedJobs.mark(job.public_slug);
    const { container } = render(JobRow, { job });
    expect(container.querySelector('.opacity-90')?.querySelector('h3')).toBeTruthy();
    expect(container.querySelector('.opacity-80')).toBeNull();
  });

  // The signal row sits behind a guard listing every signal that can put a chip there. A
  // card can carry the AI-interview label while having nothing else for that row, and the
  // badge would then be correct and invisible.
  it('shows the AI-interview badge when it is the only signal on the card', () => {
    render(JobRow, { job: { ...job, url: '', ai_interview_reports: 3 } });
    expect(screen.getByText('AI interview', { exact: false }).textContent).toContain('3');
  });
});

describe('JobRow meta and geography lines', () => {
  const visibleText = (root: Element) =>
    [...root.querySelectorAll('span')]
      .filter((s) => s.children.length === 0 && !s.closest('.hidden, .sr-only'))
      .map((s) => s.textContent?.trim())
      .join(' ');

  it('separates the plain reality age from the facts that follow it', () => {
    // Without the dot the two ran together as "Open 87d Full-time".
    const view = render(JobRow, {
      job: {
        ...job,
        reality: { class: 'stale', age_days: 87, repost_count: 0, mass_posting_count: 0, fake_freshness: false },
        enrichment: { employment_type: 'full_time' },
      },
    });
    expect(visibleText(view.container)).toMatch(/Open 87d · Full-time/);
  });

  it('puts the arrangement with the flags on its own line, not among the facts', () => {
    const view = render(JobRow, {
      job: { ...job, work_mode: 'remote', countries: ['US'], enrichment: { employment_type: 'full_time' } },
    });
    const remote = screen.getByText('Remote');
    const geoLine = remote.closest('div');
    expect(geoLine?.textContent).not.toContain('Full-time');
    expect(geoLine?.querySelector('img, svg, [aria-label]')).toBeTruthy();
    expect(view.container.textContent).toContain('Full-time');
  });
});

describe('JobRow badge evidence', () => {
  it('keeps employer publication evidence on the stretched link', () => {
    const view = render(JobRow, { job: { ...job, direct_apply: true, url: '' } });
    expect(view.container.querySelector('h3 a')?.getAttribute('title')).toContain(
      'Published by the employer on freehire',
    );
  });

  it('keeps prior application evidence on the stretched link', () => {
    markAppliedToCompany(job.company_slug);
    const view = render(JobRow, { job });
    expect(view.container.querySelector('h3 a')?.getAttribute('title')).toContain(
      'You already applied to a position at this company',
    );
  });
});

describe('sponsored cards', () => {
  const sponsored = { ...job, sponsored: true, sponsored_url: '/api/v1/sponsored/go/tok' } as Job;

  it('labels a paid slot in text and routes the card link through the click redirect', () => {
    render(JobRow, { job: sponsored });
    expect(screen.getByText('Sponsored')).toBeTruthy();
    const link = screen.getByRole('link', { name: /Engineer at Acme/ });
    expect(link.getAttribute('href')).toBe('/api/v1/sponsored/go/tok');
    expect(link.getAttribute('rel')).toContain('sponsored');
    expect(link.getAttribute('rel')).toContain('nofollow');
  });

  it('keeps the organic link and no label on an ordinary hit', () => {
    render(JobRow, { job });
    expect(screen.queryByText('Sponsored')).toBeNull();
    expect(screen.getByRole('link', { name: /Engineer at Acme/ }).getAttribute('href')).toBe('/jobs/acme-job');
  });
});
