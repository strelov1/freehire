import type { RequestEvent } from '@sveltejs/kit';
import { describe, expect, it, vi } from 'vitest';

import { ApiError } from '#lib/api.js';
import { SEARCH_BUSY_PAGE_MESSAGE } from '#lib/transientNoise.js';
import { throwSearchPageError } from './api';

vi.mock('$app/env/private', () => ({}));

function thrownBySearchPage(cause: unknown, setHeaders: RequestEvent['setHeaders']): unknown {
  try {
    throwSearchPageError(cause, setHeaders);
  } catch (error) {
    return error;
  }
}

describe('throwSearchPageError', () => {
  it.each(['search is busy, try again shortly', 'search temporarily unavailable'])(
    'renders a retry page for %s',
    (message) => {
      const setHeaders = vi.fn();
      const result = thrownBySearchPage(new ApiError(503, message), setHeaders);

      expect(result).toMatchObject({ status: 503, body: { message: SEARCH_BUSY_PAGE_MESSAGE } });
      expect(setHeaders).toHaveBeenCalledWith({ 'retry-after': '10' });
    },
  );

  it('keeps an unconfigured search reportable as a generic 503', () => {
    const setHeaders = vi.fn();
    const result = thrownBySearchPage(new ApiError(503, 'search is not available'), setHeaders);

    expect(result).toMatchObject({ status: 503, body: { message: 'Service unavailable' } });
    expect(setHeaders).not.toHaveBeenCalled();
  });

  it('answers a timed-out search with a 504', () => {
    const setHeaders = vi.fn();
    const result = thrownBySearchPage(new ApiError(504, 'API timed out'), setHeaders);

    expect(result).toMatchObject({ status: 504, body: { message: 'Gateway timeout' } });
    expect(setHeaders).not.toHaveBeenCalled();
  });

  it('rethrows other failures for normal handling', () => {
    const setHeaders = vi.fn();
    const failure = new ApiError(500, 'internal error');

    expect(thrownBySearchPage(failure, setHeaders)).toBe(failure);
    expect(setHeaders).not.toHaveBeenCalled();
  });
});
