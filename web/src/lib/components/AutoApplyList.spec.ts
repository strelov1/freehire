import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import AutoApplyList from './AutoApplyList.svelte';

vi.mock('$app/state', () => ({ page: { data: { locale: 'en' } } }));
vi.mock('$app/paths', () => ({
  resolve: (path: string, params: { id?: string } = {}) => path.replace('[id]', params.id ?? ''),
}));
vi.mock('@lucide/svelte', async () => ({
  ArrowRight: (await import('@lucide/svelte/icons/arrow-right')).default,
  RefreshCw: (await import('@lucide/svelte/icons/refresh-cw')).default,
}));
vi.mock('#lib/auth.svelte.js', () => ({ isAuthenticated: () => true }));
const { listAutoApply, getAutoApplySettings, setAutoApplySettings } = vi.hoisted(() => ({
  listAutoApply: vi.fn(),
  getAutoApplySettings: vi.fn(),
  setAutoApplySettings: vi.fn(),
}));
vi.mock('#lib/api.js', () => ({ api: { listAutoApply, getAutoApplySettings, setAutoApplySettings } }));

beforeEach(() => {
  listAutoApply.mockReset();
  getAutoApplySettings.mockReset().mockResolvedValue({ confirm_each: false });
  setAutoApplySettings.mockReset();
});

describe('Activity auto-apply list', () => {
  it('explains the empty state and the submission history window', async () => {
    listAutoApply.mockResolvedValue({ attempts: [] });
    render(AutoApplyList);
    expect(await screen.findByText('No automatic applications yet. Start one from a job page.')).toBeTruthy();
    expect(screen.getByText(/submissions from the last 30 days/)).toBeTruthy();
  });

  it('shows stopped and submitted applications with links to their tracking details', async () => {
    listAutoApply.mockResolvedValue({
      attempts: [
        {
          job_slug: 'engineer-abc',
          title: 'Software Engineer',
          company: 'Example',
          status: 'blocked',
          last_activity_at: '2026-11-13T12:00:00Z',
        },
        {
          job_slug: 'designer-def',
          title: 'Designer',
          company: 'Studio',
          status: 'submitted',
          last_activity_at: '2026-11-12T12:00:00Z',
        },
      ],
    });
    render(AutoApplyList);
    const link = await screen.findByRole('link', { name: /Software Engineer/ });
    expect(link.getAttribute('href')).toBe('/my/tracking/engineer-abc?tab=auto_apply');
    expect(screen.getByText('Needs attention')).toBeTruthy();
    expect(screen.getByText('Submitted')).toBeTruthy();
    expect(screen.getByText('Open the application to see what stopped it and what to do next.')).toBeTruthy();
  });

  it('does not call an attempt the employer already held submitted', async () => {
    listAutoApply.mockResolvedValue({
      attempts: [
        {
          job_slug: 'analyst-ghi',
          title: 'Analyst',
          company: 'Example',
          status: 'already_applied',
          last_activity_at: '2026-11-12T12:00:00Z',
        },
      ],
    });
    render(AutoApplyList);
    expect(await screen.findByText('Already applied')).toBeTruthy();
    expect(
      screen.getByText("The employer's site says your application is already there. We won't send it again."),
    ).toBeTruthy();
    expect(screen.queryByText('Submitted')).toBeNull();
  });

  it('lets the candidate retry a failed read', async () => {
    listAutoApply.mockRejectedValueOnce(new Error('offline')).mockResolvedValueOnce({ attempts: [] });
    render(AutoApplyList);
    expect(await screen.findByText("Couldn't load your automatic applications.")).toBeTruthy();
    await fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
    expect(await screen.findByText('No automatic applications yet. Start one from a job page.')).toBeTruthy();
    expect(listAutoApply).toHaveBeenCalledTimes(2);
  });

  it('turns on confirming every application', async () => {
    listAutoApply.mockResolvedValue({ attempts: [] });
    setAutoApplySettings.mockResolvedValue({ confirm_each: true });
    render(AutoApplyList);
    const toggle = await screen.findByRole('switch', { name: 'Confirm every application' });
    await waitFor(() => expect(toggle.hasAttribute('disabled')).toBe(false));
    await fireEvent.click(toggle);
    expect(setAutoApplySettings).toHaveBeenCalledWith({ confirm_each: true });
    await waitFor(() => expect(toggle.getAttribute('aria-checked')).toBe('true'));
  });

  it('reads the setting again on refresh after a failed first read', async () => {
    listAutoApply.mockResolvedValue({ attempts: [] });
    getAutoApplySettings
      .mockReset()
      .mockRejectedValueOnce(new Error('offline'))
      .mockResolvedValueOnce({ confirm_each: true });
    render(AutoApplyList);
    expect(await screen.findByText("Couldn't load this setting.")).toBeTruthy();
    await fireEvent.click(screen.getByRole('button', { name: /Refresh/ }));
    const toggle = screen.getByRole('switch', { name: 'Confirm every application' });
    await waitFor(() => expect(toggle.getAttribute('aria-checked')).toBe('true'));
    expect(screen.queryByText("Couldn't load this setting.")).toBeNull();
  });
});
