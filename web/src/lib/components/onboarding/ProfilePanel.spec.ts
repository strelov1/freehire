import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';

// The alias dictionary is fetched once the panel shows; here the fetch fails.
vi.mock('#lib/skillDictionary.js', () => {
  throw new Error('chunk failed to load');
});

import type { Panel } from '#lib/onboardingFlow.js';
import ProfilePanel from './ProfilePanel.svelte';

const panel: Panel = {
  role: 'backend',
  level: 'senior',
  skills: ['go'],
  where: 'any',
  country: '',
  region: '',
  salaryMin: null,
  currency: 'USD',
};

describe('ProfilePanel', () => {
  it('takes a skill as typed when the alias dictionary fails to load', async () => {
    const onedit = vi.fn();
    render(ProfilePanel, { panel, parse: null, onedit });
    const add = screen.getByLabelText('Add a skill') as HTMLInputElement;
    await waitFor(() => expect(add.disabled).toBe(false));
    await fireEvent.input(add, { target: { value: '  C++ ' } });
    await fireEvent.submit(add.closest('form') as HTMLFormElement);
    // Taken as typed, lowercased: the dictionary would have made it `cpp`.
    expect(onedit).toHaveBeenCalledWith({ skills: ['go', 'c++'] });
  });
});
