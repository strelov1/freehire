import { describe, it, expect } from 'vitest';
import { AI_ARCHETYPE_LABELS, categoryLabel, titleCase } from './labels';
import { AI_ARCHETYPE_VALUES } from './generated/contracts';

describe('categoryLabel', () => {
  it('reads the shared map', () => {
    expect(categoryLabel('ml_ai')).toBe('ML / AI');
  });

  // The safety net for a vocabulary the SPA has not been taught yet — not the
  // mechanism by which known categories are labelled, which is the map above.
  it('title-cases a code it has never seen', () => {
    expect(categoryLabel('quantum_widgets')).toBe('Quantum Widgets');
  });
});

describe('titleCase', () => {
  it('capitalizes every word of a snake_case code', () => {
    expect(titleCase('network_engineering')).toBe('Network Engineering');
  });
});

describe('AI_ARCHETYPE_LABELS', () => {
  it('covers every generated archetype value with a human label', () => {
    for (const value of AI_ARCHETYPE_VALUES) {
      expect(AI_ARCHETYPE_LABELS[value], `missing label for ${value}`).toBeTruthy();
    }
  });
});
