import { beforeEach, expect, it, vi } from 'vitest';

const capture = vi.fn();
vi.mock('#lib/webErrorTelemetry.js', () => ({ webErrorTelemetry: { capture, flush: vi.fn() } }));
vi.mock('#lib/trackers.js', () => ({ startTrackersIfAllowed: vi.fn() }));
vi.stubGlobal('window', new EventTarget());
const reload = vi.fn();
vi.stubGlobal('location', { href: 'https://freehire.test/jobs/some-job', reload });

const { handleError } = await import('./hooks.client');

function hydrationError(innermost: string): DOMException {
  const error = new DOMException(
    "Failed to execute 'appendChild' on 'Node': This node type does not support this method.",
    'HierarchyRequestError',
  );
  error.stack = [
    "HierarchyRequestError: Failed to execute 'appendChild' on 'Node': This node type does not support this method.",
    innermost,
    '    at U (https://freehire.test/_app/immutable/chunks/DUQc3_34.js:1:22720)',
    '    at la (https://freehire.test/_app/immutable/chunks/Bbw-l4QP.js:11:1736)',
  ].join('\n');
  return error;
}

// An error thrown while rendering reaches handleError as kind 'unknown'.
const handle = (error: unknown) => handleError({ error, kind: 'unknown' } as Parameters<typeof handleError>[0]);

beforeEach(() => {
  capture.mockClear();
  reload.mockClear();
  const data = new Map<string, string>();
  Object.assign(window, {
    sessionStorage: {
      getItem: (k: string) => data.get(k) ?? null,
      setItem: (k: string, v: string) => void data.set(k, v),
    },
  });
});

it('drops a hydration error thrown inside an extension wrapper around appendChild', () => {
  // Production stack (2026-12-01): hydration errors reach handleError, not the window listeners.
  const error = hydrationError('    at Text.appendChild (chrome-extension://visitor/executors/101.js:1:3567)');
  const result = handle(error);
  expect(capture).not.toHaveBeenCalled();
  expect(result).toEqual({ id: expect.any(String) });
});

it('reports a hydration error our own frame threw', () => {
  const error = hydrationError('    at wn (https://freehire.test/_app/immutable/chunks/BDwGBI6l.js:1:16908)');
  const result = handle(error);
  expect(capture).toHaveBeenCalledWith(error, {
    errorId: (result as { id: string }).id,
    reportNoise: false,
    kitError: false,
  });
});

it("vouches for SvelteKit's own errors, so the report says which one it was", () => {
  // Production 2026-12-24: every click on a sign-in provider reached here as a framework 404 and
  // was reported as an opaque "Non-Error exception", about 1,500 a day (#5341).
  const error = { status: 404, message: 'Not Found' };
  handleError({ error, kind: 'framework' } as Parameters<typeof handleError>[0]);
  expect(capture).toHaveBeenCalledWith(error, expect.objectContaining({ kitError: true }));
});

it("does not vouch for a thrown object that only looks like one of SvelteKit's errors", () => {
  const error = { status: 422, message: 'me@example.com is taken' };
  handle(error);
  expect(capture).toHaveBeenCalledWith(error, expect.objectContaining({ kitError: false }));
});

it('reloads on the first module-load failure without reporting it, and reports the one the reload did not cure', () => {
  // Production 2026-12-03: a headless crawler failed to load a node chunk on every page it
  // opened, one report per page view, while the chunks were served fine.
  const failure = () =>
    new TypeError('Failed to fetch dynamically imported module: https://freehire.test/_app/immutable/nodes/74.js');
  handle(failure());
  expect(reload).toHaveBeenCalledTimes(1);
  expect(capture).not.toHaveBeenCalled();

  const error = failure();
  const result = handle(error);
  expect(reload).toHaveBeenCalledTimes(1);
  expect(capture).toHaveBeenCalledWith(error, {
    errorId: (result as { id: string }).id,
    reportNoise: true,
    kitError: false,
  });
});

it('reports an uncured module-load failure once per URL, not on every reopened page load', () => {
  // Production 2026-12-07: one automated client reopened the same page about twice a second;
  // each load failed the same chunk and, with the reload already spent, reported it again.
  const failure = () =>
    new TypeError('Failed to fetch dynamically imported module: https://freehire.test/_app/immutable/nodes/84.js');
  handle(failure()); // reloads
  handle(failure()); // reported
  handle(failure());
  handle(failure());
  expect(reload).toHaveBeenCalledTimes(1);
  expect(capture).toHaveBeenCalledTimes(1);
});

it('treats a chunk that arrived truncated like one that did not load', () => {
  // Production 2026-12-19: a distributed crawler got truncated chunks on every job page; the
  // frameless parse error was reported once per page view.
  const failure = () =>
    Object.assign(new SyntaxError('Unexpected end of input'), { stack: 'SyntaxError: Unexpected end of input' });
  handle(failure()); // reloads
  const error = failure();
  const result = handle(error); // reported once
  handle(failure());
  expect(reload).toHaveBeenCalledTimes(1);
  expect(capture).toHaveBeenCalledTimes(1);
  expect(capture).toHaveBeenCalledWith(error, {
    errorId: (result as { id: string }).id,
    reportNoise: true,
    kitError: false,
  });
});
