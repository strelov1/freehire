import { describe, expect, it } from 'vitest';
import {
  DEADLINE_PAGE_MESSAGE,
  isModuleLoadFailure,
  isTransientNoise,
  isTransientPage,
  isUnparsedModule,
  SEARCH_BUSY_PAGE_MESSAGE,
} from './transientNoise';

/** The shape `#lib/api`'s `call()` throws, without importing it — see the module's own
 *  note on why the filter duck-types instead. */
const apiError = (status: number, message: string) => Object.assign(new Error(message), { name: 'ApiError', status });

describe('isTransientNoise', () => {
  // Each case is a real production issue, named by the title Sentry grouped it under, so a
  // fragment removed from the filter fails against the event it was added for rather than
  // against an invented one.
  it.each([
    ['FREEHIRE-WEB-A: the SSR read timeout', apiError(504, 'The API did not answer within 10000ms: /api/v1/jobs/x')],
    ['FREEHIRE-WEB-1P: the visitor navigated away', apiError(499, 'client closed request')],
    ['a search-queue stall the API answered busy', apiError(503, 'search is busy, try again shortly')],
    ['a search the API timed out', apiError(503, 'search temporarily unavailable')],
    ['FREEHIRE-WEB-1K: undici could not reach the API', new TypeError('fetch failed')],
    ['FREEHIRE-WEB-X: Safari', new TypeError('Load failed')],
    ['FREEHIRE-WEB-F: Chrome', new TypeError('Failed to fetch')],
    ['FREEHIRE-WEB-1M: Firefox', new TypeError('NetworkError when attempting to fetch resource.')],
    ['FREEHIRE-WEB-K: Firefox, shorter', new TypeError('network error')],
    [
      'FREEHIRE-WEB-6: a chunk the deploy deleted',
      new TypeError('Failed to fetch dynamically imported module: https://freehire.me/_app/immutable/nodes/0.js'),
    ],
    [
      'FREEHIRE-WEB-1D: the same, Firefox wording',
      new TypeError('error loading dynamically imported module: https://freehire.me/_app/immutable/chunks/a.js'),
    ],
    ['FREEHIRE-WEB-8: the same, Safari wording', new TypeError('Importing a module script failed.')],
    [
      'FREEHIRE-WEB-1R: the suggestion box abandoning a query',
      Object.assign(new Error('signal is aborted without reason'), { name: 'AbortError' }),
    ],
    // The abort and timeout entries below had no test, which is how a filter entry becomes
    // an assertion nobody can check. Each is a distinct MECHANISM, not a spelling: by class
    // name, by the DOMException's own default text, and by a class name flattened into the
    // message — the shape a rejected promise takes when it is re-thrown as
    // `new Error(String(err))` and loses its name on the way.
    ['an abort carrying only the DOMException default text', new Error('The operation was aborted.')],
    ['an abort whose class name survived only in its message', new Error('AbortError: the read was cancelled')],
    [
      'a timeout from AbortSignal.timeout(), before any ApiError wraps it',
      Object.assign(new Error('signal timed out'), { name: 'TimeoutError' }),
    ],
  ])('drops %s', (_, err) => {
    expect(isTransientNoise(err)).toBe(true);
  });

  // The other half of the rule, and the half worth a test: a filter that swallows a defect
  // is worse than the noise it was written for, because the quota it protects exists to
  // carry exactly these.
  it.each([
    ['a Svelte runtime crash', new Error('https://svelte.dev/e/each_key_duplicate')],
    ['a real code defect', new TypeError("Cannot read properties of undefined (reading 'slug')")],
    ['an API 500', apiError(500, 'internal server error')],
    ['an API 404', apiError(404, 'not found')],
    // A status alone proves nothing: only our own ApiError carries one that means "the
    // upstream was slow", so the same number on anything else must still be reported.
    ['a 504 on something that is not an ApiError', Object.assign(new Error('boom'), { status: 504 })],
    [
      'a 503 on something that is not an ApiError',
      Object.assign(new Error('search is busy, try again shortly'), { status: 503 }),
    ],
    // Only search's busy 503 is a condition: the API's other 503s go unreported there.
    ['a 503 for a deployment without search', apiError(503, 'search is not available')],
    ['a 503 for a failed session read', apiError(503, 'service temporarily unavailable')],
  ])('reports %s', (_, err) => {
    expect(isTransientNoise(err)).toBe(false);
  });

  // Whatever it cannot read, it reports: silence is the failure mode this filter must not
  // introduce. FREEHIRE-WEB-29 is a rejected promise whose reason was an object with no keys.
  it.each([[null], [undefined], ['a thrown string'], [42], [{}]])('reports what it cannot read: %s', (err) => {
    expect(isTransientNoise(err)).toBe(false);
  });
});

describe('isModuleLoadFailure', () => {
  it.each([
    [
      'Chrome',
      new TypeError('Failed to fetch dynamically imported module: https://freehire.me/_app/immutable/nodes/74.js'),
    ],
    [
      'Firefox',
      new TypeError('error loading dynamically imported module: https://freehire.me/_app/immutable/chunks/a.js'),
    ],
    ['Safari', new TypeError('Importing a module script failed.')],
  ])('recognizes the %s wording, which is also transient noise', (_browser, error) => {
    expect(isModuleLoadFailure(error)).toBe(true);
    expect(isTransientNoise(error)).toBe(true);
  });

  it.each([
    ['a plain transport failure', new TypeError('Failed to fetch')],
    ['an abort', Object.assign(new Error('signal is aborted without reason'), { name: 'AbortError' })],
    ['a defect', new TypeError("undefined is not an object (evaluating 'x.length')")],
    ['no error at all', undefined],
    ['a string', 'Importing a module script failed.'],
  ])('ignores %s', (_label, error) => {
    expect(isModuleLoadFailure(error)).toBe(false);
  });
});

describe('isUnparsedModule', () => {
  const frameless = (message: string) => Object.assign(new SyntaxError(message), { stack: `SyntaxError: ${message}` });

  // Production 2026-12-19: a crawler's truncated chunk responses, one report per page view.
  // Production 2026-12-21: the same crawler, same frameless stack, but the chunk parsed and
  // only its export was missing.
  it.each([
    ['Unexpected end of input'],
    ['Invalid or unexpected token'],
    ["The requested module './a.js' does not provide an export named 't'"],
  ])('recognizes a chunk that did not link: %s', (message) => {
    expect(isUnparsedModule(frameless(message))).toBe(true);
    expect(isTransientNoise(frameless(message))).toBe(true);
  });

  it.each([
    [
      'a parse error with frames',
      Object.assign(new SyntaxError('Unexpected token'), {
        stack: 'SyntaxError: Unexpected token\n    at parse (https://freehire.me/_app/immutable/chunks/a.js:1:2)',
      }),
    ],
    [
      'a missing export after a deploy',
      Object.assign(new SyntaxError("The requested module './a.js' does not provide an export named 't'"), {
        stack: "SyntaxError: The requested module './a.js' does not provide an export named 't'\n    at x",
      }),
    ],
    ['a frameless error of another class', Object.assign(new TypeError('x'), { stack: 'TypeError: x' })],
    ['no error at all', undefined],
  ])('ignores %s', (_label, error) => {
    expect(isUnparsedModule(error)).toBe(false);
  });
});

describe('isTransientPage', () => {
  it.each([
    [
      "the 503 a search-backed route renders for the API's busy 503",
      { status: 503, message: SEARCH_BUSY_PAGE_MESSAGE },
    ],
    ['the 504 a route renders for an API past the SSR deadline', { status: 504, message: DEADLINE_PAGE_MESSAGE }],
  ])('recognizes %s', (_label, error) => {
    expect(isTransientPage(error)).toBe(true);
  });

  it.each([
    ['another 503 page', { status: 503, message: 'Service unavailable' }],
    ['the same words on a 500', { status: 500, message: SEARCH_BUSY_PAGE_MESSAGE }],
    ['an unhandled exception', new Error(SEARCH_BUSY_PAGE_MESSAGE)],
    ['no error at all', undefined],
  ])('reports %s', (_label, error) => {
    expect(isTransientPage(error)).toBe(false);
  });
});
