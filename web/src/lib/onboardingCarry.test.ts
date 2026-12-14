import { describe, expect, it, vi } from 'vitest';

import { carryFailureMessage, carryInto, type CarryDeps, type CarryInput } from './onboardingCarry';
import type { UserProfile } from './types';

const input: CarryInput = {
  file: new Blob(['%PDF'], { type: 'application/pdf' }),
  fileName: 'cv.pdf',
  panel: {
    role: 'backend',
    level: 'senior',
    skills: ['go'],
    where: 'remote',
    country: 'br',
    region: '',
    salaryMin: null,
    currency: 'USD',
  },
};

function deps(over: Partial<CarryDeps> = {}): CarryDeps {
  return {
    uploadCv: vi.fn(() => Promise.resolve()),
    saveProfile: vi.fn((d) => Promise.resolve({ ...d, saved: true } as unknown as UserProfile)),
    savePay: vi.fn(() => Promise.resolve()),
    enableAlert: vi.fn(() => Promise.resolve()),
    completeOnboarding: vi.fn(() => Promise.resolve()),
    ...over,
  };
}

describe('carryInto', () => {
  it('runs every step and reports nothing when all succeed', async () => {
    const d = deps();
    expect(await carryInto(input, d)).toEqual([]);
    const file = vi.mocked(d.uploadCv).mock.calls[0]?.[0];
    expect(file).toBeInstanceOf(File);
    expect(file?.name).toBe('cv.pdf');
    expect(vi.mocked(d.saveProfile).mock.calls[0]?.[0]).toMatchObject({
      specializations: ['backend'],
      seniorities: ['senior'],
      skills: ['go'],
    });
    // The alert is built from the profile as the server saved it.
    expect(vi.mocked(d.enableAlert).mock.calls[0]?.[0]).toMatchObject({ saved: true });
    expect(d.completeOnboarding).toHaveBeenCalled();
  });

  it('still runs the other steps when one fails, and names it', async () => {
    const d = deps({ enableAlert: vi.fn(() => Promise.reject(new Error('no'))) });
    expect(await carryInto(input, d)).toEqual(['alert']);
    expect(d.uploadCv).toHaveBeenCalled();
    expect(d.saveProfile).toHaveBeenCalled();
    expect(d.completeOnboarding).toHaveBeenCalled();
  });

  it('subscribes the alert from the panel when the profile save failed', async () => {
    const d = deps({ saveProfile: vi.fn(() => Promise.reject(new Error('400'))) });
    expect(await carryInto(input, d)).toEqual(['profile']);
    expect(vi.mocked(d.enableAlert).mock.calls[0]?.[0]).toMatchObject({ specializations: ['backend'] });
  });

  it('runs only the steps asked for on a retry', async () => {
    const d = deps();
    expect(await carryInto(input, d, ['cv'])).toEqual([]);
    expect(d.uploadCv).toHaveBeenCalled();
    expect(d.saveProfile).not.toHaveBeenCalled();
    expect(d.enableAlert).not.toHaveBeenCalled();
  });

  it('stores the minimum pay with the profile, and leaves a stated salary alone without one', async () => {
    const d = deps();
    expect(await carryInto({ ...input, panel: { ...input.panel, salaryMin: 120_000, currency: 'EUR' } }, d)).toEqual(
      [],
    );
    expect(d.savePay).toHaveBeenCalledWith({ amount: 120_000, currency: 'EUR' });

    const none = deps();
    await carryInto(input, none);
    expect(none.savePay).not.toHaveBeenCalled();
  });

  it('starts the pay save with the profile save, not after it', async () => {
    let finishProfile: (p: UserProfile) => void = () => {};
    const d = deps({ saveProfile: vi.fn(() => new Promise<UserProfile>((r) => (finishProfile = r))) });
    const done = carryInto({ ...input, panel: { ...input.panel, salaryMin: 90_000 } }, d);
    await Promise.resolve();
    // Sent before the profile answers: a session change meanwhile cannot redirect it.
    expect(d.savePay).toHaveBeenCalled();
    expect(d.enableAlert).not.toHaveBeenCalled();
    finishProfile({ saved: true } as unknown as UserProfile);
    expect(await done).toEqual([]);
  });

  it('reports a failed pay save as the profile step, so trying again saves both', async () => {
    const d = deps({ savePay: vi.fn(() => Promise.reject(new Error('400'))) });
    const withPay = { ...input, panel: { ...input.panel, salaryMin: 90_000 } };
    expect(await carryInto(withPay, d)).toEqual(['profile']);
    // The alert still follows the profile as the server saved it.
    expect(vi.mocked(d.enableAlert).mock.calls[0]?.[0]).toMatchObject({ saved: true });
  });

  it('does not report a failed completion mark, which only re-offers the flow', async () => {
    const d = deps({ completeOnboarding: vi.fn(() => Promise.reject(new Error('503'))) });
    expect(await carryInto(input, d)).toEqual([]);
  });
});

describe('a search described in words', () => {
  it('has no CV to store, and saves the profile and alert', async () => {
    const d = deps();
    expect(await carryInto({ ...input, file: null }, d)).toEqual([]);
    expect(d.uploadCv).not.toHaveBeenCalled();
    expect(d.saveProfile).toHaveBeenCalled();
    expect(d.enableAlert).toHaveBeenCalled();
  });
});

describe('carryFailureMessage', () => {
  it('names what did not save', () => {
    expect(carryFailureMessage(['alert'])).toBe("Your account is ready, but we couldn't save the email alert.");
    expect(carryFailureMessage(['cv', 'profile'])).toBe(
      "Your account is ready, but we couldn't save your CV and your search profile.",
    );
  });
});
