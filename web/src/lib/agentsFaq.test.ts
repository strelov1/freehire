import { describe, expect, it } from 'vitest';
import { AGENTS_FAQ } from './agentsFaq';

describe('AGENTS_FAQ', () => {
  it('carries entries', () => {
    expect(AGENTS_FAQ.length).toBeGreaterThan(0);
  });

  it('asks each question once', () => {
    const questions = AGENTS_FAQ.map((f) => f.question);
    expect(new Set(questions).size).toBe(questions.length);
  });

  it('answers every question', () => {
    for (const { question, answer } of AGENTS_FAQ) {
      expect(question.trim(), `question: ${question}`).not.toBe('');
      expect(answer.trim(), `answer to: ${question}`).not.toBe('');
    }
  });
});
