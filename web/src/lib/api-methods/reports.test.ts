import { expect, it, vi } from 'vitest';
import { reportsApi } from './reports';

// A mix-up here would turn a plain close into a removal for good, and the screen would not show it.
it.each([
  ['close', { close_job: true, remove_job: false }],
  ['remove', { close_job: false, remove_job: true }],
  ['resolve', { close_job: false, remove_job: false }],
] as const)('resolves a report as "%s" with the flags of that decision', async (kind, flags) => {
  const requestData = vi.fn().mockResolvedValue({});
  const api = reportsApi({ baseUrl: '', call: vi.fn(), request: vi.fn(), requestData });
  await api.resolveReport(7, kind, 'gone', true);
  expect(requestData).toHaveBeenCalledWith('/api/v1/reports/7/resolve', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ ...flags, note: 'gone', notify_reporter: true }),
  });
});
