import { beforeEach, describe, expect, it, vi } from 'vitest';
import { ApiError } from '#lib/api.js';

vi.mock('$app/env/private', () => ({
  OTEL_EXPORTER_OTLP_LOGS_ENDPOINT: undefined,
  OTEL_EXPORTER_OTLP_ENDPOINT: undefined,
}));
vi.mock('$app/env/public', () => ({
  PUBLIC_OTEL_ENVIRONMENT: undefined,
  PUBLIC_OTEL_SERVICE_VERSION: undefined,
}));

const { handleError } = await import('./hooks.server');

// A throw out of a `load` that nothing translated reaches handleError as kind 'unknown',
// and whatever the hook returns overrides SvelteKit's 500.
const handle = (error: unknown) => handleError({ error, kind: 'unknown' } as Parameters<typeof handleError>[0]);

describe('handleError', () => {
  const log = vi.spyOn(console, 'error').mockImplementation(() => {});
  beforeEach(() => log.mockClear());

  it("answers the API's refusal of the URL with a 400, not a broken page", () => {
    expect(handle(new ApiError(400, 'invalid params'))).toEqual({ status: 400, message: 'invalid params' });
    expect(log).not.toHaveBeenCalled();
  });

  it.each([new ApiError(401, 'unauthorized'), new ApiError(500, 'internal error'), new Error('broken')])(
    'keeps %s a reported 500',
    (error) => {
      expect(handle(error)).toBeUndefined();
      expect(log).toHaveBeenCalledOnce();
    },
  );
});
