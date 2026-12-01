import { describe, expect, it } from 'vitest';
import { htmlToMarkdown } from './htmlToMarkdown.js';

describe('htmlToMarkdown', () => {
  it('keeps a <br> a single line break, not a paragraph', () => {
    expect(htmlToMarkdown('<p>First line<br>\nSecond line</p>\n<p>Next</p>')).toBe('First line\nSecond line\n\nNext');
  });
});
