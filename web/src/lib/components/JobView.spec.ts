import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { tick } from 'svelte';
import type { DirectApplyForm, Job, UserJob, UserProfile } from '#lib/types.js';
import {
  ensureAppliedCompaniesLoaded,
  hasAppliedToCompany,
  markAppliedToCompany,
} from '#lib/appliedCompanies.svelte.js';
import { resetUserStores } from '#lib/userResource.svelte.js';
import { profileStore } from '#lib/profile.svelte.js';
import { markViewed } from '#lib/viewedJobs.svelte.js';
import JobView from './JobView.svelte';
import JobRow from './JobRow.svelte';

vi.mock('$app/env', () => ({ browser: true }));
vi.mock('$app/state', () => ({
  page: { data: { locale: 'en' }, url: new URL('http://localhost/jobs/acme-job'), state: {} },
}));
vi.mock('$app/paths', () => ({ resolve: (p: string) => p, base: '', assets: '' }));
const { goto } = vi.hoisted(() => ({ goto: vi.fn() }));
vi.mock('$app/navigation', () => ({ goto }));
const session = vi.hoisted(() => ({ userID: 7 as number | null }));
vi.mock('#lib/auth.svelte.js', () => ({
  isAuthenticated: () => session.userID !== null,
  currentUser: () => (session.userID === null ? null : { id: session.userID }),
}));
vi.mock('#lib/analytics.js', () => ({ track() {} }));

const deferredReport = vi.hoisted(() => Promise.withResolvers<undefined>());
vi.mock('./ReportDialog.svelte', async (importOriginal) => {
  await deferredReport.promise;
  return importOriginal();
});

const {
  dismissJob,
  undismissJob,
  markJobApplied,
  listAppliedCompanySlugs,
  listSavedSlugs,
  getProfile,
  getDirectApplyForm,
  getCompany,
  recordEmployerVacancyApplyClick,
} = vi.hoisted(() => ({
  getCompany: vi.fn(async () => ({ company: null as unknown })),
  dismissJob: vi.fn(),
  undismissJob: vi.fn(),
  markJobApplied: vi.fn(),
  listAppliedCompanySlugs: vi.fn(),
  listSavedSlugs: vi.fn(),
  getProfile: vi.fn(),
  getDirectApplyForm: vi.fn(),
  recordEmployerVacancyApplyClick: vi.fn(async (_slug: string) => {}),
}));
vi.mock('#lib/api.js', () => ({
  ApiError: class extends Error {},
  RESUME_MAX_MB: 10,
  api: {
    dismissJob,
    undismissJob,
    markJobApplied,
    listAppliedCompanySlugs,
    listDismissedSlugs: async () => [],
    listSavedSlugs,
    getProfile,
    getDirectApplyForm,
    recordEmployerVacancyApplyClick,
    countThreads: async () => 0,
    myPlan: async () => null,
    recordJobView: async () => null,
    getMatchAnalysis: async () => null,
    getCompany,
    listThreads: async () => ({ threads: [], nextCursor: undefined }),
  },
}));

const job: Job = {
  public_slug: 'acme-job',
  source: 'greenhouse',
  manually_added: false,
  external_id: '1',
  url: 'https://example.test/apply',
  title: 'Engineer',
  company: 'Acme',
  company_slug: 'acme',
  location: '',
  description: 'Build things.',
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

beforeEach(() => {
  session.userID = 7;
  vi.stubGlobal(
    'IntersectionObserver',
    class {
      observe() {}
      disconnect() {}
    },
  );
  resetUserStores();
  dismissJob.mockReset().mockResolvedValue(undefined);
  undismissJob.mockReset().mockResolvedValue(undefined);
  markJobApplied.mockReset();
  recordEmployerVacancyApplyClick.mockClear();
  listAppliedCompanySlugs.mockReset().mockResolvedValue([]);
  listSavedSlugs.mockReset().mockResolvedValue([]);
  getProfile.mockReset().mockResolvedValue(null);
  const form: DirectApplyForm = {
    company_name: 'Acme',
    questions: [],
    open: true,
    applied: false,
    prefill: {},
    cvs: { tailored: null, has_resume: true },
  };
  getDirectApplyForm.mockReset().mockResolvedValue(form);
});

describe('JobView deferred user data', () => {
  it.each(['applied companies', 'profile'] as const)(
    'keeps a draft open after %s loads',
    async (resource) => {
      const applied = Promise.withResolvers<string[]>();
      const profile = Promise.withResolvers<UserProfile | null>();
      if (resource === 'applied companies') listAppliedCompanySlugs.mockReturnValue(applied.promise);
      else getProfile.mockReturnValue(profile.promise);
      const view = render(JobView, { job: { ...job, direct_apply: true } });
      // Let the other resource settle before opening the form.
      if (resource === 'applied companies') await profileStore.ensureLoaded();
      else await ensureAppliedCompaniesLoaded();
      await tick();
      expect(listAppliedCompanySlugs).toHaveBeenCalled();
      expect(getProfile).toHaveBeenCalled();
      const [applyButton] = screen.getAllByRole('button', { name: /^Apply/ });
      if (!applyButton) throw new Error('Missing direct application button');
      await fireEvent.click(applyButton);
      const note = await screen.findByLabelText<HTMLTextAreaElement>(
        'A note to the employer (optional)',
        {},
        { timeout: 10_000 },
      );
      await fireEvent.input(note, { target: { value: 'My application draft' } });
      if (resource === 'applied companies') {
        applied.resolve([]);
        await ensureAppliedCompaniesLoaded();
      } else {
        profile.resolve(null);
        await profileStore.ensureLoaded();
      }
      await tick();
      expect(screen.queryByRole('dialog', { name: 'Apply: Engineer' })).not.toBeNull();
      expect(screen.getByLabelText<HTMLTextAreaElement>('A note to the employer (optional)').value).toBe(
        'My application draft',
      );
      await view.rerender({ job: { ...job, public_slug: 'another-job', direct_apply: true } });
      expect(screen.queryByRole('dialog', { name: 'Apply: Engineer' })).toBeNull();
    },
    20_000,
  );
});

it.each([true, false])('records an anonymous employer vacancy Apply click (direct: %s)', async (directApply) => {
  session.userID = null;
  render(JobView, { job: { ...job, source: 'employer', direct_apply: directApply } });
  await tick();
  const [apply] = screen.getAllByRole(directApply ? 'button' : 'link', { name: /^Apply/ });
  if (!apply) throw new Error('Missing Apply control');
  await fireEvent.click(apply);
  expect(recordEmployerVacancyApplyClick).toHaveBeenCalledExactlyOnceWith('acme-job');
});

it('only opens a report for the job the user clicked', async () => {
  const view = render(JobView, { job });
  const [firstReport] = screen.getAllByRole('button', { name: 'Report this job' });
  if (!firstReport) throw new Error('Missing first job report button');
  await fireEvent.click(firstReport);
  await view.rerender({ job: { ...job, public_slug: 'another-job', company_slug: '' } });
  deferredReport.resolve(undefined);
  await import('./ReportDialog.svelte');
  await tick();
  expect(screen.queryByRole('dialog')).toBeNull();

  const [nextReport] = screen.getAllByRole('button', { name: 'Report this job' });
  if (!nextReport) throw new Error('Missing second job report button');
  await fireEvent.click(nextReport);
  expect(await screen.findByRole('dialog')).toBeTruthy();
});

describe('JobView application completion', () => {
  it('does not mark an employer in a replacement account after a delayed application', async () => {
    const response = Promise.withResolvers<UserJob>();
    markJobApplied.mockReturnValue(response.promise);
    render(JobView, { job });
    const [applyLink] = screen.getAllByRole('link', { name: /^Apply/ });
    if (!applyLink) throw new Error('Missing application link');
    await fireEvent.click(applyLink);
    await fireEvent.click(screen.getByRole('button', { name: 'Yes, save' }));
    session.userID = 8;
    resetUserStores();
    response.resolve({
      job_id: 1,
      viewed_at: '2026-10-31T12:00:00Z',
      applied_at: '2026-10-31T12:00:00Z',
      saved_at: null,
      dismissed_at: null,
      stage: 'applied',
      notes: null,
    });
    await response.promise;
    await tick();
    expect(hasAppliedToCompany('acme')).toBe(false);
  }, 20_000);

  it('marks the submitted employer when navigation happens during the request', async () => {
    const response = Promise.withResolvers<UserJob>();
    markJobApplied.mockReturnValue(response.promise);
    const view = render(JobView, { job });
    const [applyLink] = screen.getAllByRole('link', { name: /^Apply/ });
    if (!applyLink) throw new Error('Missing application link');
    await fireEvent.click(applyLink);
    await fireEvent.click(screen.getByRole('button', { name: 'Yes, save' }));
    await view.rerender({ job: { ...job, public_slug: 'globex-job', company: 'Globex', company_slug: 'globex' } });
    response.resolve({
      job_id: 1,
      viewed_at: '2026-10-31T12:00:00Z',
      applied_at: '2026-10-31T12:00:00Z',
      saved_at: null,
      dismissed_at: null,
      stage: 'applied',
      notes: null,
    });
    await waitFor(() => expect(hasAppliedToCompany('acme')).toBe(true));
    expect(hasAppliedToCompany('globex')).toBe(false);
    expect(screen.queryByText('Applied')).toBeNull();
  }, 20_000);
});

it('links the card and detail credits to the Cerulean posting independently of Apply', () => {
  const slug = 'netjets-software-engineer-columbus-2026-11-23';
  const posting = { ...job, source: 'cerulean', external_id: slug, url: '', apply_url: '/api/v1/go/acme-job' };
  const original = `https://ceruleanjobs.com/jobs/${slug}/`;
  const card = render(JobRow, { job: posting });
  expect(screen.getByRole('link', { name: 'View on Cerulean' }).getAttribute('href')).toBe(original);
  card.unmount();
  render(JobView, { job: posting });
  expect(screen.getByRole('link', { name: 'View on Cerulean' }).getAttribute('href')).toBe(original);
});

it('includes the applied employer in the card link description', () => {
  markAppliedToCompany('acme');
  render(JobRow, { job });
  const link = screen.getByRole('link', { name: 'Engineer at Acme' });
  const description = document.getElementById(link.getAttribute('aria-describedby') ?? '');
  expect(description?.textContent).toContain('Applied to this company');
});

it('shows exact source salary bounds in the job detail summary', () => {
  render(JobView, {
    job: {
      ...job,
      enrichment: {
        salary_min: 2_501,
        salary_max: 3_000,
        salary_currency: 'EUR',
        salary_period: 'month',
      },
    },
  });
  expect(screen.getByText('2,501 – 3,000 € / mo')).not.toBeNull();
});

it('offers a LinkedIn people search when no in-product referrer is available', () => {
  render(JobView, { job });
  expect(screen.queryByRole('button', { name: 'Ask for a referral' })).toBeNull();
  const people = screen.getByRole('link', { name: /^Find people at .+ on LinkedIn$/ });
  expect(people.getAttribute('target')).toBe('_blank');
});

it('clears a referral draft when navigating to another job', async () => {
  const view = render(JobView, { job });
  await fireEvent.click(screen.getByRole('button', { name: 'Draft referral message' }));
  const profile = await screen.findByLabelText<HTMLTextAreaElement>("Contact's public profile text");
  await fireEvent.input(profile, { target: { value: 'Sam, engineer at Acme' } });

  await view.rerender({ job: { ...job, public_slug: 'globex-job', company: 'Globex', company_slug: 'globex' } });

  expect(screen.queryByLabelText("Contact's public profile text")).toBeNull();
});

it('omits the LinkedIn action when the employer name is blank', () => {
  render(JobView, { job: { ...job, company: '  ' } });
  expect(screen.queryByRole('link', { name: /^Find people at\b.*\bon LinkedIn$/ })).toBeNull();
});

it('shows an approved in-product referrer before the LinkedIn option', () => {
  render(JobView, { job: { ...job, referral_available: true } });
  const referral = screen.getByRole('button', { name: 'Ask for a referral' });
  const people = screen.getByRole('link', { name: /^Find people at .+ on LinkedIn$/ });
  expect(referral.compareDocumentPosition(people) & Node.DOCUMENT_POSITION_FOLLOWING).not.toBe(0);
});

it("states under the title that a talent network's posting comes from one", () => {
  render(JobView, { job: { ...job, collections: ['yc', 'talent-networks'] } });
  expect(screen.getByText(/^This posting comes from a talent network:/)).not.toBeNull();
});

it('says nothing of talent networks on any other posting', () => {
  render(JobView, { job: { ...job, collections: ['yc'] } });
  expect(screen.queryByText(/comes from a talent network/)).toBeNull();
});

it.each([JobView, JobRow])('shows the equity and application-form chips when the posting carries them', (component) => {
  render(component, { job: { ...job, equity: 'salary_and_equity', apply_questions: 0 } });
  expect(screen.getByText('Salary + equity')).not.toBeNull();
  expect(screen.getByText('No extra questions')).not.toBeNull();
});

it.each([JobView, JobRow])('drops the question count once the posting has closed', (component) => {
  render(component, { job: { ...job, apply_questions: 2, closed_at: '2026-10-01T00:00:00Z' } });
  expect(screen.queryByText('2 questions')).toBeNull();
});

it.each([JobView, JobRow])('shows neither chip when the posting states neither', (component) => {
  render(component, { job });
  expect(screen.queryByText(/equity/i)).toBeNull();
  expect(screen.queryByText(/question/i)).toBeNull();
});

it.each([JobView, JobRow])('shows the application deadline when the source states it', (component) => {
  const datedJob = { ...job, application_deadline: '2026-11-11' };
  const view = render(component, { job: datedJob });
  const deadline = view.container.querySelector('time[datetime="2026-11-11"]');
  expect(deadline?.textContent).toBe('2026-11-11');
  expect(deadline?.parentElement?.textContent).toContain('Apply by');
});

it('shows removal for a saved job when the card loads before the saved cache', async () => {
  listSavedSlugs.mockResolvedValue([job.public_slug]);
  render(JobRow, { job });
  expect(await screen.findByRole('button', { name: 'Remove from saved' })).toBeTruthy();
  expect(listSavedSlugs).toHaveBeenCalledOnce();
});

it('waits for saved state before toggling a card while its initial load is pending', async () => {
  const saved = Promise.withResolvers<string[]>();
  listSavedSlugs.mockReturnValue(saved.promise);
  const unsave = vi.fn().mockResolvedValue(undefined);
  render(JobRow, { job, unsave });
  await fireEvent.click(screen.getByRole('button', { name: 'Save to board' }));
  expect(unsave).not.toHaveBeenCalled();

  saved.resolve([job.public_slug]);
  await waitFor(() => expect(unsave).toHaveBeenCalledWith(job.public_slug));
});

it("keeps a card's deadline visible on the employer's own page", () => {
  const view = render(JobRow, { job: { ...job, application_deadline: '2026-11-11' }, hideCompany: true });
  const visible = [...view.container.querySelectorAll('span')].filter(
    (s) =>
      s.children.length === 0 &&
      s.textContent?.trim() === 'Apply by 2026-11-11' &&
      !s.id &&
      !s.closest('.hidden, .sr-only'),
  );
  expect(visible).toHaveLength(1);
});

it('moves the date from the rail to the meta line on touch when the card carries Apply', () => {
  const posted_at = new Date(Date.now() - 5 * 60_000).toISOString();
  const view = render(JobRow, { job: { ...job, url: 'https://example.com/apply', closed_at: undefined, posted_at } });
  const dates = [...view.container.querySelectorAll('span')].filter(
    (s) => /min/.test(s.textContent ?? '') && s.children.length === 0,
  );
  expect(dates.map((d) => d.className.includes('pointer-coarse:hidden'))).toContain(true);
  expect(dates.map((d) => d.className.includes('pointer-coarse:inline'))).toContain(true);
});

it("keeps the viewed mark visible on the employer's own page", () => {
  markViewed(job.public_slug);
  const view = render(JobRow, { job, hideCompany: true });
  const marks = [...view.container.querySelectorAll('[aria-label="You have viewed this"]')].filter(
    (m) => !m.closest('.hidden'),
  );
  expect(marks).toHaveLength(1);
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

describe('content tabs', () => {
  it('offers the Company tab only when the company has details to show', async () => {
    getCompany.mockResolvedValueOnce({ company: { slug: 'acme', name: 'Acme' } });
    const bare = render(JobView, { job });
    await tick();
    await tick();
    expect(screen.queryByRole('tab', { name: 'Company' })).toBeNull();
    bare.unmount();

    getCompany.mockResolvedValueOnce({
      company: { slug: 'acme', name: 'Acme', company_info: { description: 'Acme builds anvils.' } },
    });
    render(JobView, { job });
    expect(await screen.findByRole('tab', { name: 'Company' })).not.toBeNull();
  });

  it('opens on the Discussion tab when the URL asks for it', async () => {
    const { page } = await import('$app/state');
    const url = page.url;
    page.url = new URL('http://localhost/jobs/acme-job?tab=discussion');
    try {
      render(JobView, { job });
      expect(screen.getByRole('tab', { name: 'Discussion' }).getAttribute('aria-selected')).toBe('true');
    } finally {
      page.url = url;
    }
  });

  it('puts the Discussion tab in the address so Back returns to it', async () => {
    render(JobView, { job });
    await fireEvent.click(screen.getByRole('tab', { name: 'Discussion' }));
    const [target, options] = goto.mock.calls.at(-1) ?? [];
    expect(String(target)).toBe('http://localhost/jobs/acme-job?tab=discussion');
    expect(options).toMatchObject({ replace: true, shallow: true });
  });

  it('asks a signed-out reader to sign in on the Discussion tab', async () => {
    session.userID = null; // beforeEach restores the signed-in session
    render(JobView, { job });
    await fireEvent.click(screen.getByRole('tab', { name: 'Discussion' }));
    expect(screen.getByText('Sign in to read and join the discussion.')).not.toBeNull();
    await fireEvent.click(screen.getByRole('button', { name: 'Sign in' }));
    expect(String(goto.mock.calls.at(-1)?.[0])).toContain(encodeURIComponent('?tab=discussion'));
  });
});

it.each([JobView, JobRow])('shows the source brand on the posting and its feed card', (component) => {
  render(component, { job: { ...job, source: 'whatjobs-uk' } });
  expect(screen.getByText('WhatJobs')).toBeTruthy();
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
    expect(screen.getByRole('link', { name: /Engineer at Acme/ }).getAttribute('href')).toBe('/jobs/[slug]');
  });
});

function hideJobButton() {
  const [button] = screen.getAllByRole('button', { name: 'Hide this job' });
  if (!button) throw new Error('Hide button not found');
  return button;
}

it('hides a job and allows undo on the same page', async () => {
  render(JobView, { job });
  await fireEvent.click(hideJobButton());
  expect(dismissJob).toHaveBeenCalledWith(job.public_slug);
  expect(await screen.findByText('Job hidden')).not.toBeNull();
  await fireEvent.click(screen.getByRole('button', { name: 'Undo' }));
  expect(undismissJob).toHaveBeenCalledWith(job.public_slug);
});

it('ignores a hide response after navigating to another job', async () => {
  const response = Promise.withResolvers<undefined>();
  dismissJob.mockReturnValueOnce(response.promise);
  const view = render(JobView, { job });
  await fireEvent.click(hideJobButton());
  await view.rerender({ job: { ...job, public_slug: 'other-job', title: 'Other engineer' } });
  expect((hideJobButton() as HTMLButtonElement).disabled).toBe(false);
  response.resolve(undefined);
  await tick();
  await tick();
  expect(screen.queryByText('Job hidden')).toBeNull();
  expect(screen.getAllByRole('button', { name: 'Hide this job' }).length).toBeGreaterThan(0);
});
