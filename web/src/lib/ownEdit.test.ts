import { describe, expect, it } from 'vitest';
import { withEdit } from './ownEdit';

describe('withEdit', () => {
  it('changes only the fields changed here', () => {
    const stored = { name: 'Ada', phone: '+351 900', city: 'Porto' };
    const from = { name: 'Ada', phone: '', city: 'Lisbon' };
    expect(withEdit(stored, from, { ...from, name: 'Ada Lovelace' })).toEqual({ ...stored, name: 'Ada Lovelace' });
  });

  it('takes the answer given here over one given elsewhere to the same question', () => {
    expect(withEdit({ visa: false }, { visa: undefined }, { visa: true })).toEqual({ visa: true });
  });

  it('empties a field emptied here, and no other', () => {
    const stored = { salary: 100, notice: 30 };
    expect(withEdit<typeof stored | object>(stored, { salary: 100 }, {})).toEqual({ notice: 30 });
  });

  it.each([
    {
      change: 'an item added here',
      from: ['go'],
      to: ['go', 'sql'],
      stored: ['go', 'rust'],
      is: ['go', 'rust', 'sql'],
    },
    {
      change: 'an item dropped here',
      from: ['go', 'sql'],
      to: ['go'],
      stored: ['go', 'sql', 'rust'],
      is: ['go', 'rust'],
    },
    { change: 'an item both added', from: [], to: ['sql'], stored: ['sql'], is: ['sql'] },
    { change: 'an item both changed', from: ['BSc'], to: ['BSc CS'], stored: ['BSc 2020'], is: ['BSc 2020', 'BSc CS'] },
    { change: 'an item both dropped', from: ['go', 'sql'], to: ['go'], stored: ['go'], is: ['go'] },
    { change: 'nothing', from: ['go'], to: ['go'], stored: ['rust'], is: ['rust'] },
    {
      change: 'the order, when nobody else wrote',
      from: ['a', 'b'],
      to: ['c', 'b'],
      stored: ['a', 'b'],
      is: ['c', 'b'],
    },
  ])('keeps the items of a list saved elsewhere: $change', ({ from, to, stored, is }) => {
    expect(withEdit(stored, from, to)).toEqual(is);
    expect(withEdit({ list: stored }, { list: from }, { list: to })).toEqual({ list: is });
  });

  it('reads a list that is not there as an empty one', () => {
    type Answers = { countries?: string[] };
    expect(withEdit<Answers>({ countries: ['de'] }, {}, { countries: ['pl'] })).toEqual({ countries: ['de', 'pl'] });
    expect(withEdit<Answers>({}, { countries: ['de'] }, { countries: ['de', 'pl'] })).toEqual({ countries: ['pl'] });
  });

  it('compares the items of a list by what they hold', () => {
    const [bsc, msc, phd] = [{ degree: 'BSc' }, { degree: 'MSc' }, { degree: 'PhD' }];
    expect(withEdit([{ ...bsc }, phd], [bsc], [msc])).toEqual([phd, msc]);
  });

  it('replaces a nested value as a whole', () => {
    const stored = { base: { city: 'Berlin', country: 'de' } };
    const from = { base: { city: '', country: 'pt' } };
    expect(withEdit(stored, from, { base: { city: 'Lisbon', country: 'pt' } })).toEqual({
      base: { city: 'Lisbon', country: 'pt' },
    });
  });
});
