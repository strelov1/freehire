import { fireEvent, render, screen } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import Page from './+page.svelte';

const agency = 'Smith & Sons Talent';
const email = 'owner+leads@agency.com';
const roles = 'Backend & data engineers, US remote';

async function fillIn() {
  await fireEvent.input(screen.getByRole('textbox', { name: 'Agency name' }), { target: { value: agency } });
  await fireEvent.input(screen.getByRole('textbox', { name: 'Work email' }), { target: { value: email } });
  await fireEvent.input(screen.getByRole('textbox', { name: 'Roles you place' }), { target: { value: roles } });
}

function expectRequest(body: string | null) {
  const [sender, address, places, acceptance] = (body ?? '').split('\r\n');
  expect(sender).toBe(`Agency: ${agency}`);
  expect(address).toBe(`Work email: ${email}`);
  expect(places).toBe(`Roles we place: ${roles}`);
  expect(acceptance).toMatch(
    /^On behalf of the agency, I accept the rules for using the contacts, version of \w+ \d+, \d{4}: .+\/recruiters\/leads#contact-rules$/,
  );
}

afterEach(() => {
  vi.unstubAllGlobals();
});

describe('/recruiters/leads', () => {
  it('drafts a request that records which version of the contact rules the agency accepted', async () => {
    const assign = vi.fn<(url: string) => void>();
    vi.stubGlobal('location', { assign });
    render(Page);

    await fillIn();
    await fireEvent.click(screen.getByRole('checkbox', { name: 'I accept the rules for using the contacts' }));
    await fireEvent.click(screen.getByRole('button', { name: 'Open email draft' }));

    expect(assign).toHaveBeenCalledOnce();
    const draft = new URL(assign.mock.lastCall?.[0] ?? '');
    expect(draft.protocol).toBe('mailto:');
    expect(draft.pathname).toBe('hello@freehire.me');
    expect(draft.searchParams.get('subject')).toBe('Client leads for my agency');
    expectRequest(draft.searchParams.get('body'));
  });

  it('opens the same request in Gmail for a browser with no mail app', async () => {
    const assign = vi.fn<(url: string) => void>();
    const open = vi.fn<(url: string) => void>();
    vi.stubGlobal('location', { assign });
    vi.stubGlobal('open', open);
    render(Page);

    await fillIn();
    await fireEvent.click(screen.getByRole('checkbox', { name: 'I accept the rules for using the contacts' }));
    await fireEvent.click(screen.getByRole('button', { name: 'Open in Gmail' }));

    expect(assign).not.toHaveBeenCalled();
    expect(open).toHaveBeenCalledOnce();
    const draft = new URL(open.mock.lastCall?.[0] ?? '');
    expect(draft.host).toBe('mail.google.com');
    expect(draft.searchParams.get('to')).toBe('hello@freehire.me');
    expectRequest(draft.searchParams.get('body'));
  });

  it.each(['Open email draft', 'Open in Gmail'])(
    'drafts nothing with "%s" until the rules are accepted',
    async (name) => {
      const assign = vi.fn<(url: string) => void>();
      const open = vi.fn<(url: string) => void>();
      vi.stubGlobal('location', { assign });
      vi.stubGlobal('open', open);
      render(Page);

      await fillIn();
      await fireEvent.click(screen.getByRole('button', { name }));

      expect(assign).not.toHaveBeenCalled();
      expect(open).not.toHaveBeenCalled();
    },
  );
});
