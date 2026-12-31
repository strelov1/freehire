import { fireEvent, render, screen } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import type { Job } from '#lib/types.js';
import JobClosedNotice from './JobClosedNotice.svelte';

vi.mock('$app/state', () => ({
  page: { data: { locale: 'en' }, url: new URL('http://localhost/jobs/acme-job'), state: {} },
}));
vi.mock('$app/paths', () => ({
  resolve: (route: string, params?: { slug: string }) => route.replace('[slug]', params?.slug ?? '[slug]'),
  base: '',
  assets: '',
}));
const { track } = vi.hoisted(() => ({ track: vi.fn() }));
vi.mock('#lib/analytics.js', () => ({ track }));

const posting = (slug: string, fields: Partial<Job> = {}) => ({ public_slug: slug, ...fields }) as Job;
const closedJob = posting('acme-job', { closed_at: '2026-10-01T00:00:00Z' });
const twin = (n: number, fields: Partial<Job> = {}) =>
  posting(`twin-${n}`, { title: `Twin role ${n}`, company: `Twin ${n}`, location: 'Berlin', ...fields });
const twins = () => screen.queryAllByRole('link', { name: /Twin role/ });
const more = () => screen.queryByRole('link', { name: /See more similar jobs/ });

describe('JobClosedNotice similar postings', () => {
  it('lists the first three open ones and links the rest', async () => {
    const similar = [twin(0, { closed_at: '2026-10-02T00:00:00Z' }), twin(1), twin(2), twin(3), twin(4)];
    render(JobClosedNotice, { job: closedJob, similar });
    expect(twins().map((a) => a.getAttribute('href'))).toEqual(['/jobs/twin-1', '/jobs/twin-2', '/jobs/twin-3']);
    expect(twins()[0]?.textContent).toContain('Twin role 1');
    expect(twins()[0]?.textContent).toContain('Twin 1 · Berlin');
    expect(more()?.getAttribute('href')).toBe('#similar-jobs');
    await fireEvent.click(twins()[0] as Element);
    expect(track).toHaveBeenCalledWith('job_closed_similar_click', { slug: 'acme-job', to: 'twin-1' });
  });

  it('offers no "more" link when it already lists them all', () => {
    render(JobClosedNotice, { job: closedJob, similar: [twin(1), twin(2)] });
    expect(twins()).toHaveLength(2);
    expect(more()).toBeNull();
  });

  it('says nothing about an open posting', () => {
    render(JobClosedNotice, { job: posting('acme-job'), similar: [twin(1)] });
    expect(twins()).toHaveLength(0);
  });
});
