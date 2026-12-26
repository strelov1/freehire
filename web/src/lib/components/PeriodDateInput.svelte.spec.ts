import { fireEvent, render, screen } from '@testing-library/svelte';
import { describe, expect, it } from 'vitest';
import type { PeriodDate } from '#lib/types.js';
import PeriodDateInput from './PeriodDateInput.svelte';

/** The box as a form holds it: `held` is the date the form would save. */
function box(held?: PeriodDate) {
  let value = $state.raw(held);
  render(PeriodDateInput, {
    props: {
      label: 'Start',
      get value() {
        return value;
      },
      set value(next) {
        value = next;
      },
    },
  });
  const input = () => screen.getByLabelText<HTMLInputElement>('Start');
  return {
    held: () => value,
    shown: () => input().value,
    type: (text: string) => fireEvent.input(input(), { target: { value: text } }),
    leave: () => fireEvent.blur(input()),
  };
}

const june = { year: 2015, month: 6 };

describe('PeriodDateInput', () => {
  // What Chrome's month control reports while 2019 is typed over the year.
  it('takes a month once its year is typed whole, and leaves the digits before that in the box', async () => {
    const { held, shown, type } = box(june);
    for (const part of ['0002-06', '0020-06', '0201-06']) {
      await type(part);
      expect(shown()).toBe(part);
      expect(held()).toEqual(june);
    }
    await type('2019-06');
    expect(held()).toEqual({ year: 2019, month: 6 });
    expect(shown()).toBe('2019-06');
  });

  it('takes a bare year the same way', async () => {
    const { held, shown, type } = box({ year: 2015 });
    await type('201');
    expect(shown()).toBe('201');
    expect(held()).toEqual({ year: 2015 });
    await type('2018');
    expect(held()).toEqual({ year: 2018 });
  });

  it.each([
    { over: june, typed: '0201-06', back: '2015-06' },
    { over: { year: 2015 }, typed: '3015', back: '2015' },
    { over: undefined, typed: '0020-06', back: '' },
  ])('shows the date it holds again when it is left on $typed', async ({ over, typed, back }) => {
    const { held, leave, shown, type } = box(over);
    await type(typed);
    await leave();
    expect(shown()).toBe(back);
    expect(held()).toEqual(over);
  });

  it('drops the date when the box is emptied', async () => {
    const { held, type } = box(june);
    await type('');
    expect(held()).toBeUndefined();
  });

  // A control with one of its parts deleted reports nothing too, but says that it is not empty.
  it('keeps the date while a part of it is being typed again', async () => {
    const { held, leave, shown, type } = box(june);
    Object.defineProperty(screen.getByLabelText('Start'), 'validity', { value: { badInput: true } });
    await type('');
    expect(held()).toEqual(june);
    await leave();
    expect(shown()).toBe('2015-06');
  });

  it('keeps the year when the month is not remembered', async () => {
    const { held, shown } = box(june);
    await fireEvent.click(screen.getByRole('button', { name: "I don't remember the month" }));
    expect(held()).toEqual({ year: 2015 });
    expect(shown()).toBe('2015');
  });
});
