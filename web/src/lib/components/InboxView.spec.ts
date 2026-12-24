import { fireEvent, render, screen } from '@testing-library/svelte';
import { tick } from 'svelte';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { EmailBody, InboxMessage } from '#lib/api.js';
import InboxView from './InboxView.svelte';

vi.mock('$app/state', () => ({ page: { data: { locale: 'en' }, url: new URL('http://localhost/my/inbox') } }));
vi.mock('$app/navigation', () => ({ replaceState: vi.fn() }));
const { getEmail, getInbox } = vi.hoisted(() => ({ getEmail: vi.fn(), getInbox: vi.fn() }));
vi.mock('#lib/api.js', () => ({
  api: {
    getEmail,
    getInbox,
    gmailStatus: async () => ({ connected: true }),
    mailboxStatus: async () => ({ address: '' }),
    listMyJobs: async () => ({ items: [] }),
  },
}));

const mail = (id: number, subject: string) =>
  ({
    id,
    subject,
    from_addr: 'talent@acme.test',
    from_name: 'Acme',
    received_at: '2026-10-31T12:00:00Z',
  }) as InboxMessage;

const body = (id: number, subject: string, text: string) =>
  ({ ...mail(id, subject), body_text: text, body_html: '' }) as EmailBody;

const offer = body(1, 'Offer letter', 'OFFER BODY');
const slot = body(2, 'Interview slot', 'SLOT BODY');

async function settle(promise: Promise<unknown>) {
  await promise.catch(() => {});
  await tick();
}

// The first message's fetch is still in flight when the second one is opened.
async function openBoth() {
  const first = Promise.withResolvers<EmailBody>();
  const second = Promise.withResolvers<EmailBody>();
  getEmail.mockImplementation((id: number) => (id === 1 ? first.promise : second.promise));
  render(InboxView);
  await fireEvent.click(await screen.findByRole('button', { name: /Offer letter/ }));
  await fireEvent.click(screen.getByRole('button', { name: /Interview slot/ }));
  return { first, second };
}

describe('InboxView', () => {
  beforeEach(() => {
    getEmail.mockReset();
    getInbox.mockResolvedValue({
      items: [mail(1, 'Offer letter'), mail(2, 'Interview slot')],
      total: 2,
      hidden: 0,
      hasMore: false,
    });
  });

  it('keeps the open message when an earlier one arrives last', async () => {
    const { first, second } = await openBoth();
    second.resolve(slot);
    await settle(second.promise);
    first.resolve(offer);
    await settle(first.promise);

    expect(screen.getByText('SLOT BODY')).not.toBeNull();
    expect(screen.queryByText('OFFER BODY')).toBeNull();
  });

  it('keeps loading the open message when an earlier one arrives first', async () => {
    const { first, second } = await openBoth();
    first.resolve(offer);
    await settle(first.promise);

    expect(screen.queryByText('OFFER BODY')).toBeNull();
    expect(screen.getByText('Loading…')).not.toBeNull();

    second.resolve(slot);
    await settle(second.promise);
    expect(screen.getByText('SLOT BODY')).not.toBeNull();
  });

  it('shows no error when an earlier message fails', async () => {
    const { first, second } = await openBoth();
    second.resolve(slot);
    await settle(second.promise);
    first.reject(new Error('boom'));
    await settle(first.promise);

    expect(screen.getByText('SLOT BODY')).not.toBeNull();
    expect(screen.queryByRole('button', { name: 'Dismiss error' })).toBeNull();
  });

  it('stops loading when the message arrives after going back to the list', async () => {
    const first = Promise.withResolvers<EmailBody>();
    getEmail.mockReturnValue(first.promise);
    render(InboxView);
    await fireEvent.click(await screen.findByRole('button', { name: /Offer letter/ }));
    await fireEvent.click(screen.getByRole('button', { name: 'Inbox' }));
    first.resolve(offer);
    await settle(first.promise);

    expect(screen.queryByText('OFFER BODY')).toBeNull();
    expect(screen.queryByText('Loading…')).toBeNull();
  });
});
