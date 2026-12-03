import { fireEvent, render, screen } from '@testing-library/svelte';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import JobSourceRow from './JobSourceRow.svelte';

vi.mock('$app/paths', () => ({ resolve: (path: string) => path }));

const { avoidSource, unavoidSource, syncProfileAlert, promptSignIn } = vi.hoisted(() => ({
  avoidSource: vi.fn(),
  unavoidSource: vi.fn(),
  syncProfileAlert: vi.fn(),
  promptSignIn: vi.fn(),
}));

const profileStoreMock = vi.hoisted(() => ({
  loaded: true,
  profile: { excluded_sources: [] as string[] },
  ensureLoaded: vi.fn(),
  avoidSource,
  unavoidSource,
}));

const authMock = vi.hoisted(() => ({ signedIn: true }));

vi.mock('#lib/profile.svelte.js', () => ({ profileStore: profileStoreMock }));
vi.mock('#lib/auth.svelte.js', () => ({ isAuthenticated: () => authMock.signedIn }));
vi.mock('#lib/profileAlertSync.js', () => ({ syncProfileAlert }));
vi.mock('#lib/signin.js', () => ({ promptSignIn }));

beforeEach(() => {
  vi.clearAllMocks();
  profileStoreMock.profile = { excluded_sources: [] };
  authMock.signedIn = true;
  avoidSource.mockResolvedValue({});
  unavoidSource.mockResolvedValue({});
});

const props = { source: 'smartrecruiters', jobUrl: 'https://example.com/job/1' };

describe('JobSourceRow', () => {
  it('names the source the way the rest of the app does', () => {
    // The sidebar used to print the raw facet key, so the same source read
    // "smartrecruiters" here and "SmartRecruiters" on the filter panel and /sources.
    render(JobSourceRow, props);

    expect(screen.getByText('SmartRecruiters')).toBeTruthy();
    expect(screen.queryByText('smartrecruiters')).toBeNull();
  });

  it('resolves the logo from the display name, not from the source key', () => {
    // A host or a bare key gets the wrong brand or a 404 — see sourceLogoUrl.
    const { container } = render(JobSourceRow, props);

    expect(container.querySelector('img')?.getAttribute('src')).toContain('SmartRecruiters');
  });

  it('writes the avoid to the profile with the raw source key, and re-syncs the alert', async () => {
    // The key, not the label: the search facet filters on `smartrecruiters`, and the alert
    // query is built from the same list. Sending "SmartRecruiters" would store a value
    // nothing matches.
    render(JobSourceRow, props);

    await fireEvent.click(screen.getByRole('button', { name: /Avoid this source/ }));

    expect(avoidSource).toHaveBeenCalledWith('smartrecruiters');
    // Without this the exclusion never reaches the digest — the alert query is rebuilt
    // here, not on a schedule.
    expect(syncProfileAlert).toHaveBeenCalled();
  });

  it('offers to undo once the source is avoided', async () => {
    profileStoreMock.profile = { excluded_sources: ['smartrecruiters'] };
    render(JobSourceRow, props);

    const undo = screen.getByRole('button', { name: /Stop avoiding this source/ });
    await fireEvent.click(undo);

    expect(unavoidSource).toHaveBeenCalledWith('smartrecruiters');
    expect(avoidSource).not.toHaveBeenCalled();
  });

  it('reads the stored list case-insensitively', () => {
    // The server lowercases on save; nothing guarantees a caller hands us that casing.
    profileStoreMock.profile = { excluded_sources: ['SmartRecruiters'] };
    render(JobSourceRow, props);

    expect(screen.getByRole('button', { name: /Stop avoiding this source/ })).toBeTruthy();
  });

  it('is an icon inside the source chip, named for screen readers', () => {
    // Icon-only: the visible words live in the tooltip, so the accessible name has to be
    // on the button itself or a screen reader announces an unlabelled control.
    render(JobSourceRow, props);

    const button = screen.getByRole('button', { name: 'Avoid this source' });
    expect(button.textContent?.trim()).toBe('');
    expect(button.getAttribute('aria-pressed')).toBe('false');
  });

  it('shows no control at all to a signed-out reader', () => {
    authMock.signedIn = false;
    render(JobSourceRow, props);

    expect(screen.queryByRole('button')).toBeNull();
    // The source itself still renders — provenance is public.
    expect(screen.getByText('SmartRecruiters')).toBeTruthy();
  });

  it('reports a failed write instead of silently leaving the mark unchanged', async () => {
    avoidSource.mockRejectedValue(new Error('nope'));
    render(JobSourceRow, props);

    await fireEvent.click(screen.getByRole('button', { name: /Avoid this source/ }));

    expect(await screen.findByText(/Could not save that/)).toBeTruthy();
    expect(screen.getByRole('alert').textContent).toMatch(/Could not save that/);
  });

  it('offers the original Cerulean listing to signed-out readers', () => {
    authMock.signedIn = false;
    const url =
      'https://ceruleanjobs.com/jobs/netjets-software-engineer-columbus-2026-11-23/?utm_source=freehire.me&utm_medium=feed&utm_campaign=jobs-feed';
    render(JobSourceRow, { source: 'cerulean', jobUrl: url });
    expect(screen.getByRole('link', { name: 'View on Cerulean' }).getAttribute('href')).toBe(url);
  });

  it('carries the Adzuna attribution only for Adzuna', () => {
    // Required by Adzuna's API terms, not a courtesy credit.
    const { container } = render(JobSourceRow, { ...props, source: 'adzuna' });
    expect(container.textContent).toContain('Adzuna');

    const other = render(JobSourceRow, props);
    expect(other.container.textContent).not.toContain('jobs by');
  });

  it('carries the Dev Global Jobs attribution only for Dev Global Jobs', () => {
    // Required by Dev Global Jobs API terms.
    const { container } = render(JobSourceRow, { ...props, source: 'devglobaljobs' });
    expect(container.textContent).toContain('Powered by Dev Global Jobs');

    const other = render(JobSourceRow, props);
    expect(other.container.textContent).not.toContain('Powered by Dev Global Jobs');
  });

  it('shows, links and avoids a regional market as its brand', async () => {
    // whatjobs-uk is one of WhatJobs' per-country accounts; to a reader it is WhatJobs, and
    // the server expands the family name to every market in the filter and the avoid.
    const { container } = render(JobSourceRow, { ...props, source: 'whatjobs-uk' });

    expect(screen.getByText('WhatJobs')).toBeTruthy();
    expect(container.querySelector('a')?.getAttribute('href')).toContain('source=whatjobs');
    expect(container.querySelector('a')?.getAttribute('href')).not.toContain('whatjobs-uk');

    await fireEvent.click(screen.getByRole('button', { name: /Avoid this source/ }));

    expect(avoidSource).toHaveBeenCalledWith('whatjobs');
  });

  it('treats a stored regional avoid as the brand avoided, and undo clears it', async () => {
    // Before markets were folded this control saved the regional key itself.
    profileStoreMock.profile = { excluded_sources: ['whatjobs-uk', 'whatjobs'] };
    render(JobSourceRow, { ...props, source: 'whatjobs-de' });

    await fireEvent.click(screen.getByRole('button', { name: /Stop avoiding this source/ }));

    expect(unavoidSource).toHaveBeenCalledWith('whatjobs-uk');
    expect(unavoidSource).toHaveBeenCalledWith('whatjobs');
  });

  it('does not call the brand avoided when only one market is', async () => {
    // The search hides whatjobs-uk alone for that entry, so "avoided" would be untrue.
    profileStoreMock.profile = { excluded_sources: ['whatjobs-uk'] };
    render(JobSourceRow, { ...props, source: 'whatjobs-de' });

    await fireEvent.click(screen.getByRole('button', { name: /^Avoid this source/ }));

    expect(avoidSource).toHaveBeenCalledWith('whatjobs');
  });
});
