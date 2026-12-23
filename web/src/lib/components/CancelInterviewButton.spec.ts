import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import CancelInterviewButton from './CancelInterviewButton.svelte';

const { cancelBookingLinkInterview, StubApiError } = vi.hoisted(() => ({
  cancelBookingLinkInterview: vi.fn(),
  StubApiError: class extends Error {
    constructor(
      public status: number,
      message = 'failed',
    ) {
      super(message);
    }
  },
}));
vi.mock('#lib/api.js', () => ({ api: { cancelBookingLinkInterview }, ApiError: StubApiError }));
vi.mock('$app/state', () => ({ page: { url: new URL('http://localhost/my/interviews'), data: { locale: 'en' } } }));

// Cancelling an interview is reversible (the slot reopens) but not something a bare click
// should do: the button asks once, inline, and a 404 — the meeting began or is already
// gone — is worded as that rather than as a fault.
describe('CancelInterviewButton', () => {
  beforeEach(() => {
    cancelBookingLinkInterview.mockReset();
  });

  it('asks first and cancels only on confirm, then tells the parent', async () => {
    cancelBookingLinkInterview.mockResolvedValue({
      starts_at: '2026-12-01T09:00:00Z',
      ends_at: '2026-12-01T09:30:00Z',
    });
    const oncancelled = vi.fn();
    render(CancelInterviewButton, { interviewId: 42, oncancelled });

    expect(cancelBookingLinkInterview).not.toHaveBeenCalled();
    await fireEvent.click(screen.getByRole('button', { name: 'Cancel meeting' }));
    await fireEvent.click(screen.getByRole('button', { name: 'Yes, cancel' }));

    await waitFor(() => expect(oncancelled).toHaveBeenCalledOnce());
    expect(cancelBookingLinkInterview).toHaveBeenCalledWith(42);
  });

  it('"Keep it" closes the ask without cancelling', async () => {
    render(CancelInterviewButton, { interviewId: 42, oncancelled: vi.fn() });
    await fireEvent.click(screen.getByRole('button', { name: 'Cancel meeting' }));
    await fireEvent.click(screen.getByRole('button', { name: 'Keep it' }));

    expect(cancelBookingLinkInterview).not.toHaveBeenCalled();
    expect(screen.getByRole('button', { name: 'Cancel meeting' })).toBeTruthy();
  });

  it('words a refusal as the meeting being gone and offers to try again', async () => {
    cancelBookingLinkInterview.mockRejectedValue(new StubApiError(404, 'not found'));
    const oncancelled = vi.fn();
    render(CancelInterviewButton, { interviewId: 42, oncancelled });
    await fireEvent.click(screen.getByRole('button', { name: 'Cancel meeting' }));
    await fireEvent.click(screen.getByRole('button', { name: 'Yes, cancel' }));

    await waitFor(() => expect(screen.getByRole('alert').textContent).toContain('already'));
    expect(oncancelled).not.toHaveBeenCalled();
  });

  // A failed request leaves the controls in place, so a temporary refusal is retried from
  // the same button rather than after a remount; the alert goes with the next attempt.
  it('keeps the controls after a failed request and lets it be retried', async () => {
    cancelBookingLinkInterview
      .mockRejectedValueOnce(new StubApiError(503, 'unavailable'))
      .mockResolvedValueOnce(undefined);
    const oncancelled = vi.fn();
    render(CancelInterviewButton, { interviewId: 42, oncancelled });
    await fireEvent.click(screen.getByRole('button', { name: 'Cancel meeting' }));
    await fireEvent.click(screen.getByRole('button', { name: 'Yes, cancel' }));
    await waitFor(() => expect(screen.getByRole('alert').textContent).toContain('unavailable'));
    expect(screen.queryByRole('button', { name: 'Cancel meeting' })).not.toBeNull();

    await fireEvent.click(screen.getByRole('button', { name: 'Cancel meeting' }));
    expect(screen.queryByRole('alert')).toBeNull();
    await fireEvent.click(screen.getByRole('button', { name: 'Yes, cancel' }));
    await waitFor(() => expect(oncancelled).toHaveBeenCalledOnce());
  });
});
