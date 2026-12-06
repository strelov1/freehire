import { fireEvent, render, screen } from '@testing-library/svelte';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import ProCheckoutButton from './ProCheckoutButton.svelte';
import type { PublicPrice } from '#lib/types.js';

const { promptSignIn, openCheckout, authed, user } = vi.hoisted(() => ({
  promptSignIn: vi.fn(),
  openCheckout: vi.fn(),
  authed: { value: false },
  user: { value: null as { id: number; tier: string } | null },
}));
vi.mock('$app/paths', () => ({ resolve: (p: string) => p }));
vi.mock('#lib/signin.js', () => ({ promptSignIn }));
vi.mock('#lib/auth.svelte.js', () => ({ isAuthenticated: () => authed.value, currentUser: () => user.value }));
vi.mock('#lib/checkout.js', () => ({ openCheckout }));

const price = {
  id: 'price_m',
  amount_cents: 500,
  currency: 'usd',
  interval: 'month',
  default: true,
  tier: 'pro',
} as PublicPrice;

beforeEach(() => {
  promptSignIn.mockReset();
  openCheckout.mockReset();
  openCheckout.mockResolvedValue(undefined);
  authed.value = false;
  user.value = null;
});

describe('ProCheckoutButton', () => {
  it('links to /pricing when no price is known', () => {
    render(ProCheckoutButton, { price: null });
    expect(screen.getByRole('link', { name: 'See Pro plans' }).getAttribute('href')).toBe('/pricing');
  });

  it('quotes the price and asks a signed-out visitor to sign in', async () => {
    render(ProCheckoutButton, { price });
    await fireEvent.click(screen.getByRole('button', { name: 'Get Pro — $5/mo' }));
    expect(promptSignIn).toHaveBeenCalledOnce();
    expect(openCheckout).not.toHaveBeenCalled();
  });

  it('opens checkout for a signed-in visitor', async () => {
    authed.value = true;
    user.value = { id: 7, tier: 'free' };
    render(ProCheckoutButton, { price });
    await fireEvent.click(screen.getByRole('button', { name: 'Get Pro — $5/mo' }));
    expect(openCheckout).toHaveBeenCalledWith('price_m');
  });

  it('keeps the button usable and says so when the checkout does not open', async () => {
    authed.value = true;
    openCheckout.mockRejectedValue(new Error('down'));
    render(ProCheckoutButton, { price });
    const button = screen.getByRole('button', { name: 'Get Pro — $5/mo' });
    await fireEvent.click(button);
    expect(await screen.findByText(/Checkout is not available/)).toBeTruthy();
    expect((button as HTMLButtonElement).disabled).toBe(false);
  });

  it('sends a paid account to its plan page, never to checkout', () => {
    authed.value = true;
    user.value = { id: 7, tier: 'pro' };
    render(ProCheckoutButton, { price });
    expect(screen.getByRole('link', { name: 'Manage your plan' }).getAttribute('href')).toBe('/my/plan');
    expect(screen.queryByRole('button')).toBeNull();
    expect(openCheckout).not.toHaveBeenCalled();
  });
});
