import { describe, expect, it } from 'vitest';
import { isTranslatedLocale, LOCALE_COOKIE, SUPPORTED_LOCALES, TRANSLATED_LOCALES } from './locale';

describe('LOCALE_COOKIE', () => {
  it('is a stable, distinct cookie name', () => {
    expect(LOCALE_COOKIE).toBe('hire_lang');
  });
});

describe('isTranslatedLocale', () => {
  it('accepts every translated locale', () => {
    for (const locale of TRANSLATED_LOCALES) expect(isTranslatedLocale(locale)).toBe(true);
  });

  it('rejects a supported locale nobody has translated yet', () => {
    // This is the whole point of the second list. `users.language` accepts `es`,
    // the account picker offers it, and `t()` would resolve an `es` catalog the
    // moment one existed — but until then the resolvers must NOT hand `es` to
    // `<html lang>`, or the attribute names a language the page is not in.
    const untranslated = SUPPORTED_LOCALES.filter((l) => !TRANSLATED_LOCALES.includes(l));
    expect(untranslated).not.toEqual([]);
    for (const locale of untranslated) expect(isTranslatedLocale(locale)).toBe(false);
  });

  it('rejects an unknown, empty, null or undefined value', () => {
    expect(isTranslatedLocale('xx')).toBe(false);
    expect(isTranslatedLocale('')).toBe(false);
    expect(isTranslatedLocale(null)).toBe(false);
    expect(isTranslatedLocale(undefined)).toBe(false);
  });
});

describe('the two locale lists', () => {
  it('keeps every translated locale within the supported set', () => {
    // A locale here that `users.language` does not accept could never be
    // resolved, and would look like a translation that simply never renders.
    const unsupported = TRANSLATED_LOCALES.filter((l) => !SUPPORTED_LOCALES.includes(l));
    expect(unsupported, 'translated locales missing from SUPPORTED_LOCALES').toEqual([]);
  });

  it('always translates English', () => {
    expect(TRANSLATED_LOCALES).toContain('en');
  });
});
