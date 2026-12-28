import { render, screen } from '@testing-library/svelte';
import { describe, expect, it } from 'vitest';
import AIInterviewBadge from './AIInterviewBadge.svelte';

// Two editorial decisions that a later "improvement" would quietly undo:
//
// 1. The badge is NEUTRAL. Plenty of candidates prefer an AI screen; the badge exists so
//    somebody can recognise the practice before they meet it, not so the platform can
//    rule on it. A warning colour or an alert icon turns a fact into an accusation, and
//    a label that reads as an accusation gets discounted by the people it is for.
// 2. The badge NEVER renders without a count. One report is enough to show the label,
//    so a reader is entitled to weigh 1 differently from 40; a badge with no number
//    beside it hides exactly the difference that makes it fair.
describe('AIInterviewBadge', () => {
  it('wears the neutral muted tone, never a warning one', () => {
    const { container } = render(AIInterviewBadge, { count: 3 });
    const markup = container.innerHTML;
    for (const tone of ['warning', 'destructive', 'danger', 'text-red', 'bg-red']) {
      expect(markup).not.toContain(tone);
    }
    const badge = container.querySelector('span');
    expect(badge?.classList.contains('text-muted-foreground')).toBe(true);
    expect(badge?.classList.contains('border-border')).toBe(true);
  });

  it('renders the count beside the label', () => {
    render(AIInterviewBadge, { count: 40 });
    const badge = screen.getByText('AI interview', { exact: false });
    expect(badge.textContent?.replace(/\s+/g, ' ').trim()).toBe('AI interview 40');
    expect(badge.getAttribute('title')).toBe('40 people report this employer interviews with AI');
  });

  // A serialized 0 would otherwise claim a practice was reported when nobody reported it.
  it.each([0, undefined, null])('renders nothing for a count of %s', (count) => {
    const { container } = render(AIInterviewBadge, { count });
    expect(container.textContent?.trim()).toBe('');
    expect(container.querySelector('span')).toBeNull();
  });
});
