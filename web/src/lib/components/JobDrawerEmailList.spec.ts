import { fireEvent, render, screen } from '@testing-library/svelte';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { tick } from 'svelte';
import type { EmailBody } from '#lib/api.js';
import type { ApplicationEmail } from '#lib/types.js';
import JobDrawerEmailList from './JobDrawerEmailList.svelte';

vi.mock('$app/state', () => ({ page: { data: { locale: 'en' } } }));
const { getEmail } = vi.hoisted(() => ({ getEmail: vi.fn() }));
vi.mock('#lib/api.js', () => ({ api: { getEmail } }));

const mail = (id: number, subject: string): ApplicationEmail => ({
  id,
  subject,
  source: 'gmail',
  from_addr: 'talent@acme.test',
  from_name: 'Acme Talent',
  received_at: '2026-10-31T12:00:00Z',
  read: true,
});

const body = (text: string) => ({ body_text: text, body_html: '' }) as EmailBody;

const offer = () => screen.getByRole('button', { name: /Offer letter/ });
const slot = () => screen.getByRole('button', { name: /Re: Interview slot/ });

async function settle(promise: Promise<unknown>) {
  await promise.catch(() => {});
  await tick();
}

// The first mail's fetch is still in flight when the second mail is opened.
async function openBoth() {
  const first = Promise.withResolvers<EmailBody>();
  const second = Promise.withResolvers<EmailBody>();
  getEmail.mockImplementation((id: number) => (id === 1 ? first.promise : second.promise));
  render(JobDrawerEmailList, { emails: [mail(1, 'Offer letter'), mail(2, 'Re: Interview slot')] });
  await fireEvent.click(offer());
  await fireEvent.click(slot());
  expect(slot().getAttribute('aria-expanded')).toBe('true');
  return { first, second };
}

describe('JobDrawerEmailList', () => {
  // Braces: a function returned from the hook would run as its teardown.
  beforeEach(() => {
    getEmail.mockReset();
  });

  it('keeps the open mail under its own row when an earlier body arrives last', async () => {
    const { first, second } = await openBoth();
    second.resolve(body('SLOT BODY'));
    await settle(second.promise);
    first.resolve(body('OFFER BODY'));
    await settle(first.promise);

    expect(screen.getByText('SLOT BODY')).not.toBeNull();
    expect(screen.queryByText('OFFER BODY')).toBeNull();
  });

  it('shows no body when the open mail fails after an earlier one arrived', async () => {
    const { first, second } = await openBoth();
    first.resolve(body('OFFER BODY'));
    await settle(first.promise);
    second.reject(new Error('boom'));
    await settle(second.promise);

    expect(screen.queryByText('OFFER BODY')).toBeNull();
    expect(screen.queryByText('Loading…')).toBeNull();
  });

  it('keeps loading the open mail when an earlier body arrives', async () => {
    const { first, second } = await openBoth();
    first.resolve(body('OFFER BODY'));
    await settle(first.promise);

    expect(screen.queryByText('OFFER BODY')).toBeNull();
    expect(screen.getByText('Loading…')).not.toBeNull();

    second.resolve(body('SLOT BODY'));
    await settle(second.promise);
    expect(screen.getByText('SLOT BODY')).not.toBeNull();
  });
});
