import { describe, expect, it } from 'vitest';
import { TAILOR_FAQ } from './tailorFaq';

describe('TAILOR_FAQ', () => {
  it('carries entries', () => {
    expect(TAILOR_FAQ.length).toBeGreaterThan(0);
  });

  it('asks each question once', () => {
    const questions = TAILOR_FAQ.map((f) => f.question);
    expect(new Set(questions).size).toBe(questions.length);
  });

  it('answers every question', () => {
    for (const { question, answer } of TAILOR_FAQ) {
      expect(question.trim(), `question: ${question}`).not.toBe('');
      expect(answer.trim(), `answer to: ${question}`).not.toBe('');
    }
  });
});
