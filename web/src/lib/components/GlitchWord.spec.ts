import { render } from '@testing-library/svelte';
import { describe, expect, it } from 'vitest';

import GlitchWord from './GlitchWord.svelte';

describe('GlitchWord', () => {
  // The homepage headline is "Every <GlitchWord> job". A reader of the bare HTML (no CSS) used
  // to get "Every tech tech job": the sr-only copy and the visible copy both carried the word.
  it('puts the first word in the text once, for screen readers and text-only readers alike', () => {
    const { container } = render(GlitchWord, { props: { words: ['tech', 'legal', 'sales'] } });

    expect(container.textContent).toBe('tech');
    expect(container.querySelector('.sr-only')?.textContent).toBe('tech');
  });

  it('draws the visible word from an attribute on a span screen readers skip', () => {
    const { container } = render(GlitchWord, { props: { words: ['tech', 'legal'] } });

    const visible = container.querySelector('[aria-hidden="true"]');
    expect(visible?.getAttribute('data-word')).toBe('tech');
    expect(visible?.textContent).toBe('');
  });
});
