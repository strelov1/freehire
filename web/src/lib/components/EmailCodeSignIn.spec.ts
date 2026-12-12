import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { beforeEach, describe, expect, it, vi } from 'vitest';

const h = vi.hoisted(() => ({
  requestSignInCode: vi.fn(),
  signInWithCode: vi.fn(),
}));
vi.mock('#lib/api.js', async (importOriginal) => ({
  ...(await importOriginal<typeof import('#lib/api.js')>()),
  api: { requestSignInCode: h.requestSignInCode },
}));
vi.mock('#lib/auth.svelte.js', () => ({ signInWithCode: h.signInWithCode }));

import { ApiError } from '#lib/api.js';
import EmailCodeSignIn from './EmailCodeSignIn.svelte';

async function askForCode(email = 'me@example.com') {
  await fireEvent.input(screen.getByRole('textbox', { name: 'Email' }), { target: { value: email } });
  await fireEvent.click(screen.getByRole('button', { name: 'Continue with email' }));
}

async function enterCode(code: string) {
  await fireEvent.input(await screen.findByRole('textbox', { name: 'Code from the email' }), {
    target: { value: code },
  });
  await fireEvent.click(screen.getByRole('button', { name: 'Sign in' }));
}

beforeEach(() => {
  vi.clearAllMocks();
  h.requestSignInCode.mockResolvedValue(undefined);
});

describe('EmailCodeSignIn', () => {
  it('mails a code, then signs in with it and reports a new account', async () => {
    const onsignedin = vi.fn();
    h.signInWithCode.mockResolvedValue({ created: true });
    render(EmailCodeSignIn, { onsignedin });
    await askForCode(' me@example.com ');
    expect(h.requestSignInCode).toHaveBeenCalledWith('me@example.com');
    expect(await screen.findByText(/We sent a 6-digit code to me@example.com/)).toBeTruthy();
    await enterCode('123456');
    await waitFor(() => expect(onsignedin).toHaveBeenCalledWith(true));
    expect(h.signInWithCode).toHaveBeenCalledWith('me@example.com', '123456');
  });

  it('says a wrong or expired code does not work, and stays on the code', async () => {
    const onsignedin = vi.fn();
    h.signInWithCode.mockRejectedValue(new ApiError(400, 'invalid or already used code'));
    render(EmailCodeSignIn, { onsignedin });
    await askForCode();
    await enterCode('000000');
    expect(await screen.findByRole('alert')).toHaveProperty('textContent', 'That code is wrong or has expired.');
    expect(onsignedin).not.toHaveBeenCalled();
    expect(screen.getByRole('textbox', { name: 'Code from the email' })).toBeTruthy();
  });

  it('asks for the code already sent when another one is refused as too soon', async () => {
    h.requestSignInCode.mockRejectedValue(new ApiError(429, 'a code was just sent'));
    render(EmailCodeSignIn, { onsignedin: vi.fn() });
    await askForCode();
    expect(await screen.findByText(/A code was already sent to me@example.com/)).toBeTruthy();
    expect(screen.getByRole('textbox', { name: 'Code from the email' })).toBeTruthy();
  });

  it('says to wait an hour, and promises no code, when the hourly cap is reached', async () => {
    h.requestSignInCode.mockRejectedValue(new ApiError(429, 'too many codes', { code: 'too_many_codes' }));
    render(EmailCodeSignIn, { onsignedin: vi.fn() });
    await askForCode();
    expect(await screen.findByText(/Too many codes were sent to me@example.com this hour/)).toBeTruthy();
    // A recent code may still work, so its entry stays open.
    expect(screen.getByRole('textbox', { name: 'Code from the email' })).toBeTruthy();
  });

  it('replaces the cooldown notice when a later resend hits the hourly cap', async () => {
    h.requestSignInCode.mockRejectedValueOnce(new ApiError(429, 'a code was just sent'));
    render(EmailCodeSignIn, { onsignedin: vi.fn() });
    await askForCode();
    expect(await screen.findByText(/A code was already sent/)).toBeTruthy();
    h.requestSignInCode.mockRejectedValueOnce(new ApiError(429, 'too many codes', { code: 'too_many_codes' }));
    await fireEvent.click(screen.getByRole('button', { name: 'Send a new code' }));
    expect(await screen.findByText(/Too many codes were sent to me@example.com this hour/)).toBeTruthy();
    expect(screen.queryByText(/A code was already sent/)).toBeNull();
  });

  it('keeps the address while a new code is on its way', async () => {
    render(EmailCodeSignIn, { onsignedin: vi.fn() });
    await askForCode();
    h.requestSignInCode.mockReturnValue(new Promise(() => {}));
    await fireEvent.click(await screen.findByRole('button', { name: 'Send a new code' }));
    expect(screen.getByRole('button', { name: 'Use another email' })).toHaveProperty('disabled', true);
  });

  it('goes back to the email field to use another address', async () => {
    render(EmailCodeSignIn, { onsignedin: vi.fn() });
    await askForCode();
    await fireEvent.click(await screen.findByRole('button', { name: 'Use another email' }));
    expect(screen.getByRole('textbox', { name: 'Email' })).toBeTruthy();
  });
});
