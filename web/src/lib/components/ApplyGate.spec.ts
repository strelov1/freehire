import { fireEvent, render, screen } from '@testing-library/svelte';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import ApplyGate from './ApplyGate.svelte';
// Transformed up front: ApplyGate imports it lazily, and a cold transform outlasts findByRole.
import './ApplyGateDialog.svelte';

const { track, promptSignIn, promptLogin, catalogScale } = vi.hoisted(() => ({
  track: vi.fn(),
  promptSignIn: vi.fn(),
  promptLogin: vi.fn(),
  catalogScale: vi.fn(),
}));
vi.mock('#lib/analytics.js', () => ({ track }));
vi.mock('#lib/signin.js', () => ({ promptSignIn, promptLogin }));
vi.mock('#lib/api.js', () => ({ api: { catalogScale } }));

const url = 'https://example.test/apply';
const figures = { exact: true, unique_open_jobs: 9_068_337, companies: 1_213_829 };

async function open(props: { directApply?: boolean; company?: string } = {}) {
  const onclose = vi.fn();
  render(ApplyGate, { show: true, company: 'Acme', url, onclose, ...props });
  await screen.findByRole('button', { name: 'Sign up free' });
  // The dialog ignores clicks while it settles.
  await new Promise((resolve) => setTimeout(resolve, 450));
  return onclose;
}

describe('ApplyGate', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    catalogScale.mockResolvedValue(figures);
    vi.stubGlobal('open', vi.fn());
  });

  it('names the company and states the catalogue figures', async () => {
    await open();
    expect(screen.getByRole('heading', { name: 'Apply to Acme' })).toBeTruthy();
    expect(await screen.findByText('9,068,337')).toBeTruthy();
    expect(screen.getByText('1.2M')).toBeTruthy();
    expect(track).toHaveBeenCalledExactlyOnceWith('signin_gate_view');
  });

  it.each([
    ['an inexact snapshot', () => catalogScale.mockResolvedValue({ ...figures, exact: false })],
    ['a failed request', () => catalogScale.mockRejectedValue(new Error('offline'))],
  ])('shows no figures for %s', async (_, arrange) => {
    arrange();
    await open();
    await vi.waitFor(() => expect(screen.queryByText('open jobs')).toBeNull());
    expect(screen.queryByText('9,068,337')).toBeNull();
  });

  it.each([
    ['Sign up free', 'signin_gate_signup', promptSignIn],
    ['Sign in', 'signin_gate_signin', promptLogin],
  ])('%s is counted and starts that flow', async (name, event, flow) => {
    const onclose = await open();
    await fireEvent.click(screen.getByRole('button', { name }));
    expect(track).toHaveBeenLastCalledWith(event);
    expect(flow).toHaveBeenCalledOnce();
    expect(window.open).not.toHaveBeenCalled();
    await vi.waitFor(() => expect(onclose).toHaveBeenCalled());
  });

  it('opens the posting for a reader who continues without an account', async () => {
    await open();
    await fireEvent.click(screen.getByRole('button', { name: 'Continue to employer' }));
    expect(track).toHaveBeenLastCalledWith('signin_gate_continue');
    expect(window.open).toHaveBeenCalledWith(url, '_blank', 'noopener,noreferrer');
  });

  it('ignores the second press of a double click on Apply', async () => {
    const onclose = vi.fn();
    render(ApplyGate, { show: true, company: 'Acme', url, onclose });
    await fireEvent.click(await screen.findByRole('button', { name: 'Sign up free' }));
    await fireEvent.click(screen.getByRole('button', { name: 'Continue to employer' }));
    expect(promptSignIn).not.toHaveBeenCalled();
    expect(window.open).not.toHaveBeenCalled();
    expect(onclose).not.toHaveBeenCalled();
    expect(track).toHaveBeenCalledExactlyOnceWith('signin_gate_view');
  });

  it('offers no way around signing in for a vacancy published here', async () => {
    await open({ directApply: true });
    expect(screen.queryByRole('button', { name: 'Continue to employer' })).toBeNull();
  });
});
