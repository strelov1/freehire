import { render, screen } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';

vi.mock('$app/state', () => ({ page: { data: {}, url: new URL('http://localhost/signin?returnTo=/my/tracking') } }));
vi.mock('$app/paths', () => ({ resolve: (p: string) => p, base: '', assets: '' }));
vi.mock('$app/navigation', () => ({ goto: vi.fn() }));
vi.mock('#lib/oauthProviders.js', async (importOriginal) => ({
  ...(await importOriginal<typeof import('#lib/oauthProviders.js')>()),
  loadOAuthProviders: () => Promise.resolve(['google', 'linkedin']),
}));

import SigninPage from './+page.svelte';

// The router has no page at an API address: it reported a 404 on every click before it let the
// browser go there (#5341).
it('leaves the provider links to the browser', async () => {
  render(SigninPage);
  for (const [name, provider] of [
    ['Continue with Google', 'google'],
    ['Continue with LinkedIn', 'linkedin'],
  ]) {
    const link = await screen.findByRole('link', { name });
    expect(link.getAttribute('href')).toBe(`/api/v1/auth/oauth/${provider}/start?returnTo=%2Fmy%2Ftracking`);
    expect(link.hasAttribute('data-sveltekit-reload')).toBe(true);
  }
});

describe('where the browser blocks cookies', () => {
  afterEach(() => vi.restoreAllMocks());

  it('says that signing in needs them', async () => {
    vi.spyOn(document, 'cookie', 'get').mockReturnValue('');
    render(SigninPage);
    expect((await screen.findByRole('alert')).textContent).toContain('Your browser blocks cookies');
  });

  it('says nothing to everyone else, and leaves no cookie behind', async () => {
    render(SigninPage);
    await screen.findByRole('link', { name: 'Continue with Google' });
    expect(screen.queryByRole('alert')).toBeNull();
    expect(document.cookie).toBe('');
  });
});
