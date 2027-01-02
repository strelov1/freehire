import { describe, expect, it, vi } from 'vitest';
import { certificationNames } from './certificationNames';

describe('certificationNames', () => {
  it('names the certifications that have a page and skips the rest', async () => {
    const getCertification = vi.fn(async (slug: string) => {
      if (slug === 'gone') throw new Error('404');
      return { slug, name: `Name of ${slug}` };
    });

    await expect(certificationNames({ getCertification }, ['cka', 'gone'])).resolves.toEqual({ cka: 'Name of cka' });
  });

  it('asks about a handful at most: an address can name any number of them', async () => {
    const getCertification = vi.fn(async (slug: string) => ({ slug, name: slug }));

    await certificationNames(
      { getCertification },
      Array.from({ length: 50 }, (_, i) => `c${i}`),
    );

    expect(getCertification).toHaveBeenCalledTimes(8);
  });
});
