import { describe, expect, it } from 'vitest';
import { BUDDIES_FAQ } from './buddiesFaq';

describe('BUDDIES_FAQ', () => {
  it('carries entries', () => {
    expect(BUDDIES_FAQ.length).toBeGreaterThan(0);
  });

  it('asks each question once', () => {
    const questions = BUDDIES_FAQ.map((f) => f.question);
    expect(new Set(questions).size).toBe(questions.length);
  });

  it('answers every question', () => {
    for (const { question, answer } of BUDDIES_FAQ) {
      expect(question.trim(), `question: ${question}`).not.toBe('');
      expect(answer.trim(), `answer to: ${question}`).not.toBe('');
    }
  });
});
