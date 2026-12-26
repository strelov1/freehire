import { fireEvent, render, screen, within } from '@testing-library/svelte';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import HeaderMenu from './HeaderMenu.svelte';

const session = vi.hoisted(() => ({ signedIn: false }));
vi.mock('$app/state', () => ({ page: { data: {}, url: new URL('http://localhost/jobs'), state: {} } }));
vi.mock('$app/navigation', () => ({ goto: vi.fn(), afterNavigate: vi.fn() }));
vi.mock('$app/paths', () => ({ resolve: (path: string) => path, base: '', assets: '' }));
vi.mock('#lib/auth.svelte.js', () => ({
  isAuthenticated: () => session.signedIn,
  currentUser: () => (session.signedIn ? { id: 7, email: 'a@example.test' } : null),
  logout: vi.fn(),
}));
vi.mock('#lib/accountSetup.svelte.js', () => ({ ensureAccountSetupLoaded() {}, setupOutstanding: () => 0 }));
vi.mock('./GithubStars.svelte', () => ({ default: () => {} }));
vi.mock('./NotificationBell.svelte', () => ({ default: () => {} }));

beforeEach(() => {
  session.signedIn = false;
  vi.stubGlobal('matchMedia', () => ({ matches: true }));
});

async function openMenu() {
  await fireEvent.click(screen.getByRole('button', { name: 'Menu' }));
  return screen.getByRole('menu', { name: 'Menu' });
}

const names = (root: Element) =>
  within(root as HTMLElement)
    .queryAllByRole('menuitem')
    .map((item) => item.textContent?.trim());

// jsdom applies no CSS, so which viewport a block belongs to can only be read off its classes.
const block = (menu: Element, selector: string) => {
  const found = menu.querySelector(selector);
  if (!found) throw new Error(`no block ${selector}`);
  return found;
};
const accountBlock = (menu: Element) => block(menu, 'div[class="sm:hidden"]');
const desktopTail = (menu: Element) => block(menu, 'div[class~="hidden"][class~="sm:block"]');
const phoneBar = (menu: Element) => block(menu, 'div[class~="border-t"][class~="sm:hidden"]');

// The desktop profile/account items and Log out live in HeaderProfileMenu; this menu keeps
// the site nav and the theme toggle, plus the account items in the phone drawer.
describe('HeaderMenu desktop/mobile split', () => {
  it.each([
    [false, /^sign in$/i],
    [true, /^profile$/i],
  ])('leaves the one profile or sign-in control in the bar to HeaderProfileMenu (signed in: %s)', (signedIn, name) => {
    session.signedIn = signedIn;
    render(HeaderMenu);
    expect(screen.getAllByRole('button', { name })).toHaveLength(1);
    expect(screen.queryByRole('link', { name })).toBeNull();
  });

  // The same switcher the desktop profile menu renders, so a phone and a laptop offer the
  // same way into each workspace.
  it('offers a signed-in phone user the workspace switcher, not the section list', async () => {
    session.signedIn = true;
    render(HeaderMenu);
    const account = accountBlock(await openMenu());
    const items = names(account);
    expect(items.indexOf('Settings')).toBeGreaterThan(-1);
    expect(items.indexOf('Settings')).toBeLessThan(items.indexOf('Submit a job'));
    const links = [...account.querySelectorAll('a')].map((a) => a.getAttribute('href'));
    // Buddies is a workspace of its own, with no sections to expand.
    expect(links).toEqual(['/buddies', '/submit']);
  });

  it('keeps the theme toggle but no auth action at the end of the desktop dropdown', async () => {
    session.signedIn = true;
    render(HeaderMenu);
    expect(names(desktopTail(await openMenu()))).toEqual(['Dark theme']);
  });

  it.each([
    [false, 'Sign in'],
    [true, 'Log out'],
  ])('pins the auth action to the phone bottom bar (signed in: %s)', async (signedIn, action) => {
    session.signedIn = signedIn;
    render(HeaderMenu);
    expect(names(phoneBar(await openMenu()))).toContain(action);
  });

  it('lists Open immediately after About', async () => {
    render(HeaderMenu);
    const items = names(await openMenu());
    expect(items[items.indexOf('About') + 1]).toBe('Open');
  });
});
