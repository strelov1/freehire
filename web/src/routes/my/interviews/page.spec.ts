import { render, screen, within } from '@testing-library/svelte';
import { expect, it, vi } from 'vitest';
import Page from './+page.svelte';

const { myInterviews } = vi.hoisted(() => ({ myInterviews: vi.fn() }));
vi.mock('#lib/api.js', () => ({ api: { myInterviews }, ApiError: class extends Error {} }));
vi.mock('#lib/assistant/api.js', () => ({ createInterviewSession: vi.fn(), listSessions: async () => [] }));
vi.mock('#lib/auth.svelte.js', () => ({ currentUser: () => null }));
vi.mock('$app/navigation', () => ({ goto: vi.fn() }));
vi.mock('$app/state', () => ({ page: { url: new URL('http://localhost/my/interviews'), data: { locale: 'en' } } }));

it('shows a cancelled meeting in its own section, with nothing left to do about it', async () => {
  const start = Date.now() + 86_400_000;
  myInterviews.mockResolvedValue([
    {
      id: 42,
      status: 'cancelled',
      source: 'booking_link',
      role_title: 'Backend Engineer',
      company_slug: 'acme',
      job_slug: 'backend-engineer',
      starts_at: new Date(start).toISOString(),
      ends_at: new Date(start + 1_800_000).toISOString(),
    },
  ]);
  render(Page);

  const section = await screen.findByRole('region', { name: 'Cancelled interviews' });
  expect(within(section).getByText('Backend Engineer')).toBeTruthy();
  expect(within(section).queryByRole('button')).toBeNull();
  expect(within(screen.getByRole('region', { name: 'Upcoming' })).queryByText('Backend Engineer')).toBeNull();
});
