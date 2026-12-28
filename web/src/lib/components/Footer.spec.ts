import { render, screen, within } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import { APP_STORE_URL } from '#lib/appLinks.js';
import { EXTENSION_FIREFOX_URL, EXTENSION_STORE_URL } from '#lib/extensionLinks.js';
import Footer from './Footer.svelte';

vi.mock('$app/paths', () => ({ resolve: (path: string) => path, base: '', assets: '' }));

// The account shell (/my/*) needs a footer, but not the marketing one: the link columns,
// the popular-collections strip and the badges are noise next to an app surface with its
// own sidebar nav. `compact` keeps the bottom bar and drops the rest.
const marketingLandmarks = ['Product', 'Features', 'Resources', 'Company', 'Popular collections'];
const storeNames = [/App Store/, /Chrome Web Store/, /Get the add-on for\s*Firefox/];

function expectBottomBar() {
  expect(screen.getByText(/©/)).toBeTruthy();
  expect(screen.getByRole('button', { name: 'Cookie settings' })).toBeTruthy();
  expect(screen.getByRole('link', { name: 'GitHub' })).toBeTruthy();
  expect(screen.getByRole('link', { name: 'View source on GitHub' })).toBeTruthy();
}

// The bar's own wrapper: the box that carries its divider.
const bottomBarWrapper = () => screen.getByText(/©/).parentElement?.parentElement?.parentElement;

describe('Footer', () => {
  it('draws the link groups, popular collections and Product Hunt badge by default', () => {
    render(Footer);
    for (const name of marketingLandmarks) expect(screen.getByRole('navigation', { name })).toBeTruthy();
    expect(screen.getByRole('link', { name: /Product Hunt/ })).toBeTruthy();
    expect(screen.queryByRole('navigation', { name: 'Essential links' })).toBeNull();
    expectBottomBar();
    expect(bottomBarWrapper()?.classList.contains('border-t')).toBe(true);
  });

  it('keeps only the essential links and the bottom bar when compact', () => {
    render(Footer, { compact: true });
    for (const name of marketingLandmarks) expect(screen.queryByRole('navigation', { name })).toBeNull();
    expect(screen.queryByRole('link', { name: /Product Hunt/ })).toBeNull();
    expect(screen.queryByRole('link', { name: /Infracircle/ })).toBeNull();
    for (const name of storeNames) expect(screen.queryByRole('link', { name })).toBeNull();
    expect(screen.getByRole('navigation', { name: 'Essential links' })).toBeTruthy();
    expectBottomBar();
    // No divider from a section that is not rendered.
    expect(bottomBarWrapper()?.classList.contains('border-t')).toBe(false);
  });

  it('links the wide Infracircle badge to Freehire’s infrastructure profile', () => {
    render(Footer);
    const profile = 'https://infracircle.dev/runs-on-metal/freehire';
    const link = screen.getByRole('link', { name: 'Infracircle profile for Freehire: 2 dedicated servers · Hetzner' });
    expect(link.getAttribute('href')).toBe(profile);
    expect(within(link).getByRole('img').getAttribute('src')).toBe(`${profile}.wide.svg`);
  });

  it('opens each store listing in a new tab with a safe rel', () => {
    render(Footer);
    const hrefs = storeNames.map((name) => {
      const link = screen.getByRole('link', { name });
      expect(link.getAttribute('target')).toBe('_blank');
      expect(link.getAttribute('rel')).toBe('noopener noreferrer');
      return link.getAttribute('href');
    });
    expect(hrefs).toEqual([APP_STORE_URL, EXTENSION_STORE_URL, EXTENSION_FIREFOX_URL]);
  });

  it('links the App Store listing with NO country segment', () => {
    // The listing's own share link is `/br/app/...`, which pins every visitor to the
    // Brazilian storefront — a wrong-country page still loads, so nothing downstream
    // could catch it. Without a country Apple redirects each visitor to their own.
    render(Footer);
    const href = screen.getByRole('link', { name: /App Store/ }).getAttribute('href');
    expect(href).toBe('https://apps.apple.com/app/freehire-open-job-search/id6801885119');
    expect(href).not.toMatch(/apps\.apple\.com\/[a-z]{2}\//);
  });

  it('links Dictionary immediately after Skills glossary', () => {
    render(Footer);
    const links = within(screen.getByRole('navigation', { name: 'Product' })).getAllByRole('link');
    const names = links.map((l) => l.textContent?.trim());
    const at = names.indexOf('Skills glossary');
    expect(names.slice(at, at + 3)).toEqual(['Skills glossary', 'Dictionary', 'Recruiters']);
    expect(links[at + 1]?.getAttribute('href')).toBe('/dictionary');
  });
});
