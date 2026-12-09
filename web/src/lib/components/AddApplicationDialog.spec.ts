import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { beforeEach, describe, expect, it, vi } from 'vitest';

const { resolveJd, markJobApplied } = vi.hoisted(() => ({
  resolveJd: vi.fn(),
  markJobApplied: vi.fn(),
}));

vi.mock('$app/state', () => ({ page: { data: { locale: 'en' }, url: new URL('http://localhost/my/tracking') } }));
vi.mock('#lib/api.js', async () => ({
  ApiError: (await import('#lib/api-core.js')).ApiError,
  api: { resolveJd, markJobApplied },
}));

import { ApiError } from '#lib/api-core.js';
import { todayIn } from '#lib/mentorshipCalendar.js';
import AddApplicationDialog from './AddApplicationDialog.svelte';

const today = todayIn(Intl.DateTimeFormat().resolvedOptions().timeZone);

beforeEach(() => {
  resolveJd.mockReset().mockResolvedValue('sre-acme-1a2b');
  markJobApplied.mockReset().mockResolvedValue({});
});

function setup() {
  const onadded = vi.fn();
  const onclose = vi.fn();
  render(AddApplicationDialog, { onadded, onclose });
  return { onadded, onclose };
}

const submit = () => fireEvent.click(screen.getByRole('button', { name: 'Add to board' }));

describe('AddApplicationDialog', () => {
  it('resolves a link, then records the application on the stated day', async () => {
    const { onadded, onclose } = setup();
    await fireEvent.input(screen.getByLabelText(/Link to the job posting/), {
      target: { value: ' https://jobs.example.test/42 ' },
    });
    await fireEvent.input(screen.getByLabelText(/Applied on/), { target: { value: '2026-11-30' } });
    await submit();

    await waitFor(() => expect(onadded).toHaveBeenCalledWith('sre-acme-1a2b'));
    expect(resolveJd).toHaveBeenCalledWith({ url: 'https://jobs.example.test/42' });
    expect(markJobApplied).toHaveBeenCalledWith('sre-acme-1a2b', '2026-11-30');
    await waitFor(() => expect(onclose).toHaveBeenCalled());
  });

  it('defaults the applied date to today', () => {
    setup();
    expect((screen.getByLabelText(/Applied on/) as HTMLInputElement).value).toBe(today);
  });

  it('sends role and company with the pasted text, and stands them in for a missing description', async () => {
    const { onadded } = setup();
    await fireEvent.click(screen.getByRole('tab', { name: 'Paste details' }));
    await fireEvent.input(screen.getByLabelText(/Role/), { target: { value: 'SRE' } });
    await fireEvent.input(screen.getByLabelText(/Company/), { target: { value: 'Acme' } });
    await submit();

    await waitFor(() => expect(onadded).toHaveBeenCalled());
    expect(resolveJd).toHaveBeenCalledWith({ text: 'SRE — Acme', title: 'SRE', company: 'Acme' });
    // Today goes undated: the server stamps it now instead of reading a UTC midnight.
    expect(markJobApplied).toHaveBeenCalledWith('sre-acme-1a2b', undefined);
  });

  it('bounds the date to the window the server accepts', () => {
    setup();
    const date = screen.getByLabelText(/Applied on/) as HTMLInputElement;
    expect(date.max).toBe(today);
    expect(date.min < today).toBe(true);
  });

  it('points an unreadable link at the paste tab and adds nothing', async () => {
    resolveJd.mockRejectedValue(new ApiError(422, 'could not read a vacancy from that url'));
    const { onadded, onclose } = setup();
    await fireEvent.input(screen.getByLabelText(/Link to the job posting/), {
      target: { value: 'https://example.test/careers' },
    });
    await submit();

    expect(await screen.findByText(/Paste the details instead/)).toBeTruthy();
    expect(markJobApplied).not.toHaveBeenCalled();
    expect(onadded).not.toHaveBeenCalled();
    expect(onclose).not.toHaveBeenCalled();
  });

  it('reuses the resolved job when a retry follows a failed apply', async () => {
    markJobApplied.mockRejectedValueOnce(new Error('network'));
    const { onadded } = setup();
    await fireEvent.click(screen.getByRole('tab', { name: 'Paste details' }));
    await fireEvent.input(screen.getByLabelText(/Role/), { target: { value: 'SRE' } });
    await fireEvent.input(screen.getByLabelText(/Company/), { target: { value: 'Acme' } });
    await submit();
    expect(await screen.findByText(/Couldn't add the application/)).toBeTruthy();

    await submit();
    await waitFor(() => expect(onadded).toHaveBeenCalledWith('sre-acme-1a2b'));
    expect(resolveJd).toHaveBeenCalledTimes(1);
    expect(markJobApplied).toHaveBeenCalledTimes(2);
  });
});
