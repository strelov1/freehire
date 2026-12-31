import { fireEvent, render, screen } from '@testing-library/svelte';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import JobRowApplyGate from './JobRowApplyGate.svelte';
import JobSignInGate from './JobSignInGate.svelte';

vi.mock('#lib/signin.js', () => ({ promptSignIn: vi.fn(), promptLogin: vi.fn() }));
const { track } = vi.hoisted(() => ({ track: vi.fn() }));
vi.mock('#lib/analytics.js', () => ({ track }));

const url = 'https://example.test/apply';
const gates = [
  ['the job page', () => render(JobSignInGate, { directApply: false, url, onclose: vi.fn() })],
  ['a job card', () => render(JobRowApplyGate, { show: true, title: 'Engineer', url, onclose: vi.fn() })],
] as const;

describe.each(gates)('the sign-in offer on %s counts the choice', (_, open) => {
  beforeEach(() => {
    track.mockClear();
    vi.stubGlobal('open', vi.fn());
  });

  it.each([
    ['Sign in', 'signin_gate_signin'],
    ['Sign up', 'signin_gate_signup'],
    ['Continue without signing in', 'signin_gate_continue'],
  ])('%s', async (name, event) => {
    open();
    track.mockClear(); // the card's gate has already counted its view
    await fireEvent.click(screen.getByRole('button', { name }));
    expect(track).toHaveBeenCalledExactlyOnceWith(event);
  });
});
