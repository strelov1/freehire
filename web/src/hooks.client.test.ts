import { beforeEach, expect, it, vi } from 'vitest';

const capture = vi.fn();
vi.mock('#lib/webErrorTelemetry.js', () => ({ webErrorTelemetry: { capture, flush: vi.fn() } }));
vi.mock('#lib/trackers.js', () => ({ startTrackersIfAllowed: vi.fn() }));
vi.stubGlobal('window', new EventTarget());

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

beforeEach(() => capture.mockClear());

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
  expect(capture).toHaveBeenCalledWith(error, { errorId: (result as { id: string }).id, reportNoise: false });
});
