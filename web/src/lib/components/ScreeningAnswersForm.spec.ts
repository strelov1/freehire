import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { Answers } from '#lib/generated/contracts.js';
import ScreeningAnswersForm from './ScreeningAnswersForm.svelte';

const page = vi.hoisted(() => ({ data: { locale: 'en' }, url: new URL('http://localhost/') }));
vi.mock('$app/state', () => ({ page }));

const { updateScreeningAnswers, getScreeningAnswers } = vi.hoisted(() => ({
  updateScreeningAnswers: vi.fn(),
  getScreeningAnswers: vi.fn(),
}));
vi.mock('#lib/api.js', () => ({
  api: { updateScreeningAnswers, getScreeningAnswers },
  ApiError: class extends Error {},
}));

beforeEach(() => {
  page.data.locale = 'en';
  updateScreeningAnswers.mockReset().mockImplementation((patch) => Promise.resolve(patch));
  getScreeningAnswers.mockReset().mockResolvedValue(null);
});

/** The form over the answers the server holds. */
function open(answers: Answers) {
  getScreeningAnswers.mockResolvedValue(answers);
  return render(ScreeningAnswersForm, { props: { answers } });
}

describe('ScreeningAnswersForm — autosave', () => {
  it('saves a country picked from the list as its code', async () => {
    open({});

    await fireEvent.input(screen.getByRole('textbox', { name: 'Authorized to work in' }), {
      target: { value: 'Germ' },
    });
    await fireEvent.click(screen.getByRole('button', { name: /Germany/ }));

    await waitFor(() => expect(updateScreeningAnswers).toHaveBeenCalledWith({ authorized_countries: ['de'] }));
  });

  const EU = 'at be bg cy cz de dk ee es fi fr gr hr hu ie it lt lu lv mt nl pl pt ro se si sk'.split(' ');

  it('adds all 27 EU countries from one shortcut, saving only country codes', async () => {
    open({ authorized_countries: ['br', 'de'] });

    await fireEvent.input(screen.getByRole('textbox', { name: 'Authorized to work in' }), {
      target: { value: 'EU' },
    });
    await fireEvent.click(screen.getByRole('button', { name: /European Union/ }));

    await waitFor(() => expect(updateScreeningAnswers).toHaveBeenCalled());
    const saved = updateScreeningAnswers.mock.lastCall?.[0].authorized_countries as string[];
    expect([...saved].sort()).toEqual(['br', ...EU].sort());
  });

  it('removes every EU country when the shortcut is picked with all of them present', async () => {
    open({ authorized_countries: ['br', ...EU] });

    await fireEvent.input(screen.getByRole('textbox', { name: 'Authorized to work in' }), {
      target: { value: 'EU' },
    });
    const pill = screen.getByRole('button', { name: /European Union/ });
    expect(pill.getAttribute('aria-pressed')).toBe('true');
    await fireEvent.click(pill);

    await waitFor(() => expect(updateScreeningAnswers).toHaveBeenCalledWith({ authorized_countries: ['br'] }));
  });

  it('offers only the countries the server accepts', async () => {
    open({});

    // North Korea is an ISO country the server's dictionary does not place, so the
    // endpoint would refuse it.
    await fireEvent.input(screen.getByRole('textbox', { name: 'Authorized to work in' }), {
      target: { value: 'North K' },
    });

    expect(screen.queryByRole('button', { name: /North Korea/ })).toBeNull();
  });

  it("finds a country by its name in the reader's language", async () => {
    page.data.locale = 'ru';
    open({});

    await fireEvent.input(screen.getByRole('textbox', { name: 'Есть разрешение на работу в' }), {
      target: { value: 'Германия' },
    });

    expect(screen.getByRole('button', { name: /Германия/ })).toBeTruthy();
    expect(screen.queryByRole('button', { name: /Germany/ })).toBeNull();
  });

  it('still finds a country by its English name on a translated form', async () => {
    page.data.locale = 'ru';
    open({});

    await fireEvent.input(screen.getByRole('textbox', { name: 'Есть разрешение на работу в' }), {
      target: { value: 'Germany' },
    });

    expect(screen.getByRole('button', { name: /Германия/ })).toBeTruthy();
  });

  it('keeps the currency marked while another answer changes', async () => {
    open({});
    const currency = screen.getByRole('textbox', { name: 'Currency (ISO 4217)' });

    await fireEvent.input(currency, { target: { value: 'US' } });
    await fireEvent.blur(currency);
    await fireEvent.change(screen.getByRole('combobox', { name: 'Need visa sponsorship?' }), {
      target: { value: 'no' },
    });

    expect(screen.getByText('Currency must be a three-letter code, like USD.')).toBeTruthy();
    expect(updateScreeningAnswers).not.toHaveBeenCalled();
  });

  it('marks a half-typed currency on leaving it and does not save it', async () => {
    open({});
    const currency = screen.getByRole('textbox', { name: 'Currency (ISO 4217)' });

    await fireEvent.input(currency, { target: { value: 'US' } });
    await fireEvent.blur(currency);
    await fireEvent.focusOut(currency);

    expect(screen.getByText('Currency must be a three-letter code, like USD.')).toBeTruthy();
    expect(updateScreeningAnswers).not.toHaveBeenCalled();

    await fireEvent.input(currency, { target: { value: 'usd' } });
    await fireEvent.focusOut(currency);
    await waitFor(() => expect(updateScreeningAnswers).toHaveBeenCalledWith({ desired_salary_currency: 'usd' }));
  });

  it('saves a dropdown the moment it is picked', async () => {
    open({});

    await fireEvent.change(screen.getByRole('combobox', { name: 'Need visa sponsorship?' }), {
      target: { value: 'no' },
    });

    await waitFor(() => expect(updateScreeningAnswers).toHaveBeenCalledWith({ visa_sponsorship_needed: false }));
    expect(screen.queryByRole('button', { name: /save/i })).toBeNull();
  });

  it('marks a salary that is not a number and does not save it', async () => {
    open({});
    const salary = screen.getByRole('textbox', { name: 'Desired salary amount' });

    await fireEvent.input(salary, { target: { value: '12k' } });
    await fireEvent.focusOut(salary);

    expect(screen.getByText('Desired salary amount must be a whole number above zero.')).toBeTruthy();
    expect(salary.getAttribute('aria-invalid')).toBe('true');
    expect(updateScreeningAnswers).not.toHaveBeenCalled();
  });

  it('marks a negative or fractional number the endpoint would refuse', async () => {
    open({});
    const notice = screen.getByRole('textbox', { name: 'Notice period (days)' });
    const salary = screen.getByRole('textbox', { name: 'Desired salary amount' });

    await fireEvent.input(notice, { target: { value: '-5' } });
    await fireEvent.focusOut(notice);
    expect(screen.getByText('Notice period (days) must be a whole number.')).toBeTruthy();

    await fireEvent.input(notice, { target: { value: '0' } });
    await fireEvent.input(salary, { target: { value: '1000.5' } });
    await fireEvent.focusOut(salary);
    expect(screen.getByText('Desired salary amount must be a whole number above zero.')).toBeTruthy();
    expect(updateScreeningAnswers).not.toHaveBeenCalled();
  });

  it('refuses hexadecimal or exponent text that Number() would read as a number', async () => {
    open({});
    const notice = screen.getByRole('textbox', { name: 'Notice period (days)' });

    for (const value of ['0x10', '1e2']) {
      await fireEvent.input(notice, { target: { value } });
      await fireEvent.focusOut(notice);
      expect(notice.getAttribute('aria-invalid')).toBe('true');
    }
    expect(updateScreeningAnswers).not.toHaveBeenCalled();
  });

  it('marks a comma that does not group by three instead of reading it as thousands', async () => {
    open({});
    const salary = screen.getByRole('textbox', { name: 'Desired salary amount' });

    await fireEvent.input(salary, { target: { value: '120,00' } });
    await fireEvent.focusOut(salary);

    expect(salary.getAttribute('aria-invalid')).toBe('true');
    expect(updateScreeningAnswers).not.toHaveBeenCalled();
  });

  it('marks a bad number after the pause, without waiting for focus to leave', async () => {
    vi.useFakeTimers();
    open({});
    const salary = screen.getByRole('textbox', { name: 'Desired salary amount' });

    await fireEvent.input(salary, { target: { value: '12k' } });
    await vi.advanceTimersByTimeAsync(1100);

    expect(salary.getAttribute('aria-invalid')).toBe('true');
    vi.useRealTimers();
  });

  it('reads a thousands separator as part of the number', async () => {
    open({});
    const salary = screen.getByRole('textbox', { name: 'Desired salary amount' });

    await fireEvent.input(salary, { target: { value: '120,000' } });
    await fireEvent.focusOut(salary);

    await waitFor(() => expect(updateScreeningAnswers).toHaveBeenCalledWith({ desired_salary_amount: 120000 }));
  });

  it('withdraws an answer that is emptied', async () => {
    open({ notice_period_days: 30, desired_salary_amount: 90000 });
    const salary = screen.getByRole('textbox', { name: 'Desired salary amount' });

    await fireEvent.input(salary, { target: { value: '' } });
    await fireEvent.focusOut(salary);

    await waitFor(() => expect(updateScreeningAnswers).toHaveBeenCalledWith({ clear: ['desired_salary_amount'] }));
  });

  it('withdraws a country list emptied to nothing', async () => {
    open({ authorized_countries: ['pl'] });

    await fireEvent.click(screen.getByRole('button', { name: /Poland/ }));

    await waitFor(() => expect(updateScreeningAnswers).toHaveBeenCalledWith({ clear: ['authorized_countries'] }));
  });

  it('offers Undo for an answer filled in for the first time too', async () => {
    open({});
    const salary = screen.getByRole('textbox', { name: 'Desired salary amount' });

    await fireEvent.input(salary, { target: { value: '90000' } });
    await fireEvent.focusOut(salary);

    expect(await screen.findByRole('button', { name: 'Undo' })).toBeTruthy();
  });

  it('saves only the answer changed here when the others changed elsewhere', async () => {
    const { rerender } = open({ visa_sponsorship_needed: true });
    const salary = screen.getByRole('textbox', { name: 'Desired salary amount' });
    await fireEvent.input(salary, { target: { value: '12k' } });
    await fireEvent.focusOut(salary);

    // Saved in another tab, and read again here while the salary waits to be fixed.
    const elsewhere = { visa_sponsorship_needed: false, notice_period_days: 30, authorized_countries: ['pt'] };
    getScreeningAnswers.mockResolvedValue(elsewhere);
    await rerender({ answers: elsewhere });
    await fireEvent.input(salary, { target: { value: '120000' } });
    await fireEvent.focusOut(salary);

    await waitFor(() => expect(updateScreeningAnswers).toHaveBeenCalledWith({ desired_salary_amount: 120000 }));
  });

  // The consent lets auto-apply agree to an employer's privacy terms.
  describe('a privacy consent that was not saved', () => {
    const pick = (name: RegExp, value: string) =>
      fireEvent.change(screen.getByRole('combobox', { name }), { target: { value } });
    const retry = () => fireEvent.click(screen.getByRole('button', { name: 'Retry' }));
    const sent = (answers: Partial<Answers>) =>
      waitFor(() => expect(updateScreeningAnswers).toHaveBeenCalledWith(answers));

    /** The answer is picked where none was given, and its save fails. */
    async function failed(answer: 'yes' | 'no') {
      open({});
      getScreeningAnswers.mockRejectedValueOnce(new Error('offline'));
      await pick(/privacy/i, answer);
      await screen.findByRole('button', { name: 'Retry' });
    }

    it('goes out with Retry', async () => {
      await failed('yes');
      await retry();
      await sent({ privacy_consent: true });
    });

    it('goes out with the next answer', async () => {
      await failed('yes');
      await pick(/relocate/i, 'yes');
      await sent({ privacy_consent: true, willing_to_relocate: true });
    });

    it('gives way, as a Yes, to a No given in another tab', async () => {
      await failed('yes');
      getScreeningAnswers.mockResolvedValue({ privacy_consent: false });
      await pick(/relocate/i, 'yes');
      await sent({ willing_to_relocate: true });
    });

    it('replaces, as a No, a Yes given in another tab', async () => {
      await failed('no');
      getScreeningAnswers.mockResolvedValue({ privacy_consent: true });
      await retry();
      await sent({ privacy_consent: false });
    });
  });
});
