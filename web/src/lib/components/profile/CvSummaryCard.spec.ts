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
  // Only the field edited: claiming the other too would hold on to this CV's text when the next
  // one is uploaded, maybe in another tab.
  it.each([
    { field: 'Headline', cleared: { headline: '', headline_set: true } },
    { field: 'Summary', cleared: { summary: '', summary_set: true } },
  ])('keeps a cleared $field owned, and claims nothing else', async ({ field, cleared }) => {
    render(CvSummaryCard, { props: { structured } });
    const box = screen.getByRole('textbox', { name: field });

    await fireEvent.input(box, { target: { value: '' } });
    await fireEvent.focusOut(box);

    await waitFor(() => expect(putResumeContacts).toHaveBeenCalledWith(cleared));
  });

  it('keeps a cleared field owned while a newer CV, still being read, has none', async () => {
    const { rerender } = render(CvSummaryCard, { props: { structured } });
    const headline = screen.getByRole('textbox', { name: 'Headline' });

    await fireEvent.input(headline, { target: { value: '' } });
    await rerender({ structured: { full_name: 'Ada' } });
    await fireEvent.focusOut(headline);

    await waitFor(() => expect(putResumeContacts).toHaveBeenCalledWith({ headline: '', headline_set: true }));
  });

  it('keeps a summary rewritten in another tab', async () => {
    render(CvSummaryCard, { props: { structured } });
    getResume.mockResolvedValue({ contacts: { summary: 'Rewritten.', summary_set: true } });
    const headline = screen.getByRole('textbox', { name: 'Headline' });

    await fireEvent.input(headline, { target: { value: 'Principal Engineer' } });
    await fireEvent.focusOut(headline);

    await waitFor(() =>
      expect(putResumeContacts).toHaveBeenCalledWith(
        expect.objectContaining({ headline: 'Principal Engineer', summary: 'Rewritten.' }),
      ),
    );
  });
});
