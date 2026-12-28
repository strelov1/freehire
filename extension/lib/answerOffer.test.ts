import { describe, it, expect } from 'vitest';
import { answersToOffer } from './answerOffer';
import { normalizeLabel } from './fieldKeys';
import type { FramedField } from './protocol';

function field(label: string, value: string, extra: Partial<FramedField> = {}): FramedField {
  return {
    index: 0,
    frame: 0,
    form: 0,
    tag: 'input',
    type: 'text',
    label,
    name: '',
    required: false,
    value,
    combo: false,
    ...extra,
  };
}

describe('answersToOffer', () => {
  it('offers the screening questions the candidate answered by hand', () => {
    const offers = answersToOffer(
      [field('Have you interviewed with us before?', 'No', { index: 3 }), field('Gender', '')],
      new Set(),
    );
    expect(offers).toEqual([{ key: '0:3', question: 'Have you interviewed with us before?', answer: 'No' }]);
  });

  // The profile already holds these — name, email, notice period and the rest of the
  // fixed set. Banking them as free-text answers would be a second, drifting copy.
  it('leaves out what the profile already answers', () => {
    const offers = answersToOffer([field('Email', 'a@b.c'), field('Notice period', '30 days')], new Set());
    expect(offers).toEqual([]);
  });

  // Kept, it would answer the next employer's question with this employer's manager.
  it.each(['E-mail do gestor', 'Correo del gestor', 'Teléfono (de emergencia)', 'Nombre del contacto de emergencia'])(
    "leaves out another person's contact detail: %s",
    (label) => {
      expect(answersToOffer([field(label, 'theirs')], new Set())).toEqual([]);
    },
  );

  it('offers the name of a thing, though it opens like the name of a person', () => {
    expect(answersToOffer([field('Nombre de la universidad', 'UPM')], new Set())).toHaveLength(1);
  });

  // What freehire itself wrote came FROM the profile or the bank; offering it back is noise.
  it('leaves out what the autofill wrote', () => {
    const label = 'Have you used our product before?';
    expect(answersToOffer([field(label, 'Yes')], new Set())).toHaveLength(1);
    expect(answersToOffer([field(label, 'Yes')], new Set([normalizeLabel(label)]))).toEqual([]);
  });

  // The bank refuses an answer past its limit; offering one would end in an error.
  it('leaves out an answer longer than the bank stores', () => {
    const offers = answersToOffer([field('Why us?', 'x'.repeat(2001))], new Set());
    expect(offers).toEqual([]);
  });

  it('keys each offer by frame and question index, so a repeated label stays two rows', () => {
    const offers = answersToOffer([field('Years', '3', { index: 1 }), field('Years', '5', { index: 2 })], new Set());
    expect(offers.map((o) => o.key)).toEqual(['0:1', '0:2']);
  });
});

describe('answersToOffer prefill', () => {
  it('marks answers that were on the page before the candidate typed', () => {
    const offers = answersToOffer([field('Years of Python', '6')], new Set(), new Set(['years of python']));
    expect(offers[0]?.prefilled).toBe(true);
    expect(answersToOffer([field('Years of Python', '6')], new Set())[0]?.prefilled).toBeUndefined();
  });
});
