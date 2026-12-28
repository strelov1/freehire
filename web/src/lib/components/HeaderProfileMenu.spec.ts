import { fireEvent, render, screen, within } from '@testing-library/svelte';
import { tick } from 'svelte';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { closedOverlay, openedOverlay } from '#lib/headerOverlay.js';
import HeaderProfileMenu from './HeaderProfileMenu.svelte';

const session = vi.hoisted(() => ({
  user: null as { id: number; email: string; role?: string; tier?: string } | null,
}));
const { afterNavigate } = vi.hoisted(() => ({
  afterNavigate: vi.fn<(callback: (navigation: { shallow?: boolean }) => void) => void>(),
}));
const overlay = vi.hoisted(() => ({ closed: vi.fn() }));
vi.mock('#lib/headerOverlay.js', async (importOriginal) => {
  const original = await importOriginal<typeof import('#lib/headerOverlay.js')>();
  return {
    ...original,
    closedOverlay: (close: () => void) => {
      overlay.closed(close);
      original.closedOverlay(close);
    },
  };
});
vi.mock('$app/state', () => ({ page: { data: {}, url: new URL('http://localhost/jobs'), state: {} } }));
vi.mock('$app/navigation', () => ({ goto: vi.fn(), afterNavigate }));
vi.mock('$app/paths', () => ({ resolve: (path: string) => path, base: '', assets: '' }));
vi.mock('#lib/auth.svelte.js', () => ({
  isAuthenticated: () => session.user !== null,
  currentUser: () => session.user,
  logout: vi.fn(),
}));

beforeEach(() => {
  session.user = { id: 7, email: 'a@example.test' };
  afterNavigate.mockClear();
});

const trigger = () => screen.getByRole('button', { name: /^Profile/ });
const panel = () => screen.queryByRole('menu', { name: 'Profile' });
const open = async () => {
  await fireEvent.click(trigger());
  const menu = panel();
  if (!menu) throw new Error('profile menu did not open');
  return menu;
};
// The wrapper decides at which widths the control shows; jsdom applies no CSS.
const wrapperClasses = (control: Element) => control.parentElement?.classList;

// The desktop-only profile menu: Log out must be reachable without scrolling past the site
// nav, which is why it is split from HeaderMenu.
describe('HeaderProfileMenu', () => {
  it('opens a dropdown from the profile icon', async () => {
    render(HeaderProfileMenu);
    expect(trigger().getAttribute('aria-haspopup')).toBe('menu');
    expect(trigger().getAttribute('aria-expanded')).toBe('false');
    await open();
    expect(trigger().getAttribute('aria-expanded')).toBe('true');
  });

  // The panel used to repeat every account section, which is why it needed to scroll. It
  // lists workspaces now; the sections live in the sidebar of each.
  it('lists the workspace switcher, Submit a job, Moderation, Log out, in that order', async () => {
    session.user = { id: 7, email: 'a@example.test', role: 'moderator' };
    render(HeaderProfileMenu);
    const menu = await open();
    const items = within(menu)
      .getAllByRole('menuitem')
      .map((item) => item.textContent?.trim());
    expect(items.indexOf('Settings')).toBeGreaterThan(-1);
    expect(items.slice(items.indexOf('Settings') + 1)).toEqual(['Submit a job', 'Moderation', 'Log out']);
    const links = [...menu.querySelectorAll('a')].map((a) => a.getAttribute('href'));
    // Buddies is a workspace of its own, with no sections to expand.
    expect(links).toEqual(['/buddies', '/submit', '/moderation']);
  });

  it('offers Moderation to a moderator only', async () => {
    render(HeaderProfileMenu);
    const menu = await open();
    expect(within(menu).queryByRole('menuitem', { name: 'Moderation' })).toBeNull();
  });

  it.each([
    ['an outside click', () => fireEvent.click(document.body)],
    ['Escape', () => fireEvent.keyDown(window, { key: 'Escape' })],
    ['navigation', async () => afterNavigate.mock.calls.at(-1)?.[0]({ shallow: false })],
  ])('closes on %s', async (_, leave) => {
    render(HeaderProfileMenu);
    await open();
    await leave();
    await tick();
    expect(panel()).toBeNull();
  });

  it('closes the other header overlay when it opens, and closes for the next one', async () => {
    const other = vi.fn();
    openedOverlay(other);
    render(HeaderProfileMenu);
    await open();
    expect(other).toHaveBeenCalledOnce();

    openedOverlay(other);
    await tick();
    expect(panel()).toBeNull();
    closedOverlay(other);
  });

  // A closer left registered would be called for an overlay that is no longer open.
  it('gives up its place as the active overlay when it closes', async () => {
    render(HeaderProfileMenu);
    await open();
    overlay.closed.mockClear();
    await fireEvent.keyDown(window, { key: 'Escape' });
    await tick();
    expect(overlay.closed).toHaveBeenCalledOnce();
  });

  // Labelled from sm (the visitor's main action, not a utility glyph); the word is
  // screen-reader-only on a phone, so the button keeps its accessible name at every width.
  it('shows a labelled Sign-in action with no dropdown when signed out', () => {
    session.user = null;
    render(HeaderProfileMenu);
    const signIn = screen.getByRole('button', { name: 'Sign in' });
    expect(signIn.getAttribute('title')).toBe('Sign in');
    expect(signIn.getAttribute('aria-haspopup')).toBeNull();
    expect(signIn.querySelector('svg')?.getAttribute('aria-hidden')).toBe('true');
    expect(within(signIn).getByText('Sign in').classList.contains('max-sm:sr-only')).toBe(true);
  });

  // A first-time visitor on a phone had no sign-in control outside the menu: the whole
  // component was hidden below sm. Only the signed-in profile trigger stays desktop-only.
  it('hides itself on a phone only when signed in', () => {
    const signedIn = render(HeaderProfileMenu);
    expect(wrapperClasses(trigger())?.contains('hidden')).toBe(true);
    expect(wrapperClasses(trigger())?.contains('sm:inline-flex')).toBe(true);
    signedIn.unmount();

    session.user = null;
    render(HeaderProfileMenu);
    expect(wrapperClasses(screen.getByRole('button', { name: 'Sign in' }))?.contains('hidden')).toBe(false);
  });
});

// The header-navigation spec's paying-tier badge: read from the signed-in user, shown only
// for a paying tier, and on the trigger button rather than in the dropdown.
describe('HeaderProfileMenu tier badge', () => {
  it.each([undefined, 'free'])('shows no badge for a free account (tier: %s)', (tier) => {
    session.user = { id: 7, email: 'a@example.test', tier };
    render(HeaderProfileMenu);
    const button = screen.getByRole('button', { name: 'Profile' });
    expect(button.textContent?.trim()).toBe('');
  });

  it('puts the badge on the trigger and the tier in its accessible name', async () => {
    session.user = { id: 7, email: 'a@example.test', tier: 'pro' };
    render(HeaderProfileMenu);
    const button = screen.getByRole('button', { name: 'Profile (pro)' });
    expect(within(button).getByText('pro')).toBeTruthy();
    const menu = await open();
    expect(within(menu).queryByText('pro')).toBeNull();
  });
});
