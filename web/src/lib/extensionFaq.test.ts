import { describe, expect, it } from 'vitest';
import { EXTENSION_FAQ } from './extensionFaq';

describe('EXTENSION_FAQ', () => {
  it('carries entries', () => {
    expect(EXTENSION_FAQ.length).toBeGreaterThan(0);
  });

  it('asks each question once', () => {
    const questions = EXTENSION_FAQ.map((f) => f.question);
    expect(new Set(questions).size).toBe(questions.length);
  });

  it('answers every question', () => {
    for (const { question, answer } of EXTENSION_FAQ) {
      expect(question.trim(), `question: ${question}`).not.toBe('');
      expect(answer.trim(), `answer to: ${question}`).not.toBe('');
    }
  });
});
