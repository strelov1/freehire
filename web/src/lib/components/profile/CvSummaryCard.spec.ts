import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import CvSummaryCard from './CvSummaryCard.svelte';

vi.mock('$app/state', () => ({
  page: { data: { locale: 'en' }, url: new URL('http://localhost/') },
}));

const { putResumeContacts, getResume } = vi.hoisted(() => ({
  putResumeContacts: vi.fn(),
  getResume: vi.fn(),
}));
vi.mock('#lib/api.js', () => ({ api: { putResumeContacts, getResume }, ApiError: class extends Error {} }));

const structured = {
  headline: 'Staff Backend Engineer',
  summary: 'Ten years of building services.',
};

beforeEach(() => {
  putResumeContacts.mockReset().mockImplementation((body) => Promise.resolve(body));
  getResume.mockReset().mockResolvedValue(null);
});

describe('CvSummaryCard — autosave', () => {
  it('keeps a cleared headline owned', async () => {
    render(CvSummaryCard, { props: { structured } });
    const headline = screen.getByRole('textbox', { name: 'Headline' });

    await fireEvent.input(headline, { target: { value: '' } });
    await fireEvent.focusOut(headline);

    await waitFor(() =>
      expect(putResumeContacts).toHaveBeenCalledWith(
        expect.objectContaining({ headline: '', headline_set: true, summary_set: true }),
      ),
    );
  });

  it('keeps a cleared summary owned', async () => {
    render(CvSummaryCard, { props: { structured } });
    const summary = screen.getByRole('textbox', { name: 'Summary' });

    await fireEvent.input(summary, { target: { value: '' } });
    await fireEvent.focusOut(summary);

    await waitFor(() =>
      expect(putResumeContacts).toHaveBeenCalledWith(
        expect.objectContaining({ summary: '', headline_set: true, summary_set: true }),
      ),
    );
  });
});
