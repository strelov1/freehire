import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { tick, type Component } from 'svelte';
import type { DirectApplyForm, Job, UserJob, UserProfile } from '#lib/types.js';
import {
  ensureAppliedCompaniesLoaded,
  hasAppliedToCompany,
  markAppliedToCompany,
} from '#lib/appliedCompanies.svelte.js';
import { resetUserStores } from '#lib/userResource.svelte.js';
import { profileStore } from '#lib/profile.svelte.js';
import { savedJobs } from '#lib/savedJobs.svelte.js';
import { viewedJobs } from '#lib/viewedJobs.svelte.js';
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
const { track } = vi.hoisted(() => ({ track: vi.fn() }));
vi.mock('#lib/analytics.js', () => ({ track }));

const deferredReport = vi.hoisted(() => Promise.withResolvers<undefined>());
vi.mock('./ReportDialog.svelte', async (importOriginal) => {
  await deferredReport.promise;
  return importOriginal();
});

const {
  markJobApplied,
  recordJobView,
  saveJob,
  listAppliedCompanySlugs,
  listSavedSlugs,
  getProfile,
  getDirectApplyForm,
  getCompany,
  recordEmployerVacancyApplyClick,
} = vi.hoisted(() => ({
  getCompany: vi.fn(async () => ({ company: null as unknown })),
  markJobApplied: vi.fn(),
  recordJobView: vi.fn(),
  saveJob: vi.fn(),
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
    markJobApplied,
    recordJobView,
    saveJob,
    listAppliedCompanySlugs,
    listSavedSlugs,
    getProfile,
    getDirectApplyForm,
    recordEmployerVacancyApplyClick,
    countThreads: async () => 0,
    myPlan: async () => null,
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

// The page and the feed card, which state the same facts about a posting.
const views: Component<{ job: Job }>[] = [JobView, JobRow];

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
  markJobApplied.mockReset();
  recordJobView.mockReset().mockResolvedValue(null);
  saveJob.mockReset();
  track.mockClear();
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

it('sends a signed-out reader who hides a job to sign in', async () => {
  session.userID = null;
  goto.mockClear();
  render(JobView, { job });
  const [hide] = screen.getAllByRole('button', { name: 'Hide this job' });
  if (!hide) throw new Error('Missing hide button');
  await fireEvent.click(hide);
  expect(String(goto.mock.calls.at(-1)?.[0])).toContain('/onboarding');
  expect(screen.queryByText('Job hidden')).toBeNull();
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

it('does not mark a job viewed or saved in a replacement account after delayed replies', async () => {
  const [view, save] = [Promise.withResolvers<Partial<UserJob>>(), Promise.withResolvers<Partial<UserJob>>()];
  recordJobView.mockReturnValue(view.promise);
  saveJob.mockReturnValue(save.promise);
  render(JobView, { job });
  const [button] = screen.getAllByRole('button', { name: 'Save to board' });
  if (!button) throw new Error('Missing save button');
  await fireEvent.click(button);
  session.userID = 8;
  resetUserStores();
  view.resolve({ dismissed_at: null });
  save.resolve({ saved_at: '2026-10-31T12:00:00Z' });
  await Promise.all([view.promise, save.promise]);
  await tick();

  expect(viewedJobs.has('acme-job')).toBe(false);
  expect(savedJobs.has('acme-job')).toBe(false);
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

it.each(views)('shows the equity and application-form chips when the posting carries them', (component) => {
  render(component, { job: { ...job, equity: 'salary_and_equity', apply_questions: 0 } });
  expect(screen.getByText('Salary + equity')).not.toBeNull();
  expect(screen.getByText('No extra questions')).not.toBeNull();
});

it.each(views)('drops the question count once the posting has closed', (component) => {
  render(component, { job: { ...job, apply_questions: 2, closed_at: '2026-10-01T00:00:00Z' } });
  expect(screen.queryByText('2 questions')).toBeNull();
});

it.each(views)('shows neither chip when the posting states neither', (component) => {
  render(component, { job });
  expect(screen.queryByText(/equity/i)).toBeNull();
  expect(screen.queryByText(/question/i)).toBeNull();
});

it.each(views)('shows the application deadline when the source states it', (component) => {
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
  viewedJobs.mark(job.public_slug);
  const view = render(JobRow, { job, hideCompany: true });
  const marks = [...view.container.querySelectorAll('[aria-label="You have viewed this"]')].filter(
    (m) => !m.closest('.hidden'),
  );
  expect(marks).toHaveLength(1);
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

it.each(views)('shows the source brand on the posting and its feed card', (component) => {
  render(component, { job: { ...job, source: 'whatjobs-uk' } });
  expect(screen.getByText('WhatJobs')).toBeTruthy();
});

// A closed posting withholds every Apply control, and those carried the only link to the
// posting's own page — so a reader who doubted the closure had no way to check it
// (freehire#4021). The closure notice carries that link, as a plain link rather than an Apply.
describe('JobView closure notice', () => {
  const closedJob: Job = { ...job, closed_at: '2026-10-01T00:00:00Z' };
  const original = () => screen.queryByRole('link', { name: 'View the original posting' });

  it('sits under the title, above the controls, which offer no Apply', () => {
    render(JobView, { job: closedJob });
    const notice = screen.getByText(/no longer listed as open/);
    const title = screen.getByRole('heading', { level: 1 });
    const [report] = screen.getAllByRole('button', { name: 'Report this job' });
    expect(title.compareDocumentPosition(notice) & Node.DOCUMENT_POSITION_FOLLOWING).not.toBe(0);
    expect(notice.compareDocumentPosition(report as Node) & Node.DOCUMENT_POSITION_FOLLOWING).not.toBe(0);
    expect(screen.queryByRole('link', { name: /^Apply/ })).toBeNull();
  });

  it.each([
    [{ source_url: 'https://example.test/source', apply_url: '/api/v1/go/acme-job' }, 'https://example.test/source'],
    [{ apply_url: '/api/v1/go/acme-job' }, '/api/v1/go/acme-job'],
    [{}, 'https://example.test/apply'],
  ])("links the posting's own page, unfollowed (%o)", (urls, href) => {
    render(JobView, { job: { ...closedJob, ...urls } });
    expect(original()?.getAttribute('href')).toBe(href);
    expect(original()?.getAttribute('rel')).toBe('nofollow noopener noreferrer');
  });

  it('offers no outside page for a vacancy published here', () => {
    render(JobView, { job: { ...closedJob, direct_apply: true } });
    expect(original()).toBeNull();
  });

  it('is not counted as an application', async () => {
    render(JobView, { job: { ...closedJob, source: 'employer' } });
    await fireEvent.click(original() as Element);
    expect(track).not.toHaveBeenCalledWith('job_apply', expect.anything());
    expect(recordEmployerVacancyApplyClick).not.toHaveBeenCalled();
    expect(screen.queryByRole('button', { name: 'Yes, save' })).toBeNull();
  });
});

// The on-site Apply reads whether the APPLICATION was sent, never the tracker's applied mark:
// a vacancy marked applied by hand must still take the application, and a delivered one must
// not offer Apply again because tracking lagged.
describe('JobView on-site Apply', () => {
  const directJob: Job = { ...job, url: '', direct_apply: true };
  const sentForm = { company_name: 'Acme', questions: [], open: true, prefill: {}, cvs: { tailored: null } };

  it('stays open to apply when the job is only marked applied in the tracker', async () => {
    recordJobView.mockResolvedValue({ applied_at: '2026-10-31T12:00:00Z', saved_at: null });
    render(JobView, { job: directJob });
    expect(await screen.findByText('Applied')).toBeTruthy();
    const buttons = screen.getAllByRole<HTMLButtonElement>('button', { name: /^Apply/ });
    expect(buttons.map((b) => b.disabled)).not.toContain(true);
    expect(screen.queryByRole('link', { name: /^Apply/ })).toBeNull();
  });

  it('says the application was sent, though the tracker does not show it', async () => {
    getDirectApplyForm.mockResolvedValue({ ...sentForm, applied: true });
    render(JobView, { job: directJob });
    const sent = await screen.findAllByRole<HTMLButtonElement>('button', { name: 'Application sent' });
    expect(sent.map((b) => b.disabled)).not.toContain(false);
    expect(screen.queryByRole('button', { name: /^Apply/ })).toBeNull();
  });
});
