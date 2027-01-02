import { beforeEach, describe, expect, it, vi } from 'vitest';
import { ApiError } from '#lib/api.js';

const { getCertification, listCourses } = vi.hoisted(() => ({ getCertification: vi.fn(), listCourses: vi.fn() }));
vi.mock('$app/env/private', () => ({}));
vi.mock('#lib/server/api.js', async (importOriginal) => ({
  ...(await importOriginal<typeof import('#lib/server/api.js')>()),
  serverApi: () => ({ getCertification, listCourses }),
}));

const { load } = await import('./+page.server');

const certification = { slug: 'cka', closed_at: null };
const run = async () => load({ params: { slug: 'cka' }, fetch } as unknown as Parameters<typeof load>[0]);

beforeEach(() => {
  vi.clearAllMocks();
  getCertification.mockResolvedValue(certification);
  listCourses.mockResolvedValue({ items: [{ slug: 'a' }], total: 9 });
});

describe('certification page load', () => {
  it('reads a few of the courses that name the certification, and how many there are', async () => {
    await expect(run()).resolves.toEqual({ certification, courses: { items: [{ slug: 'a' }], total: 9 } });

    const [filters, limit, offset] = listCourses.mock.calls[0] ?? [];
    expect(String(filters)).toBe('certification=cka');
    expect([limit, offset]).toEqual([4, 0]);
  });

  it('shows the certification when the courses cannot be read', async () => {
    listCourses.mockRejectedValue(new ApiError(503, 'down'));

    await expect(run()).resolves.toEqual({ certification, courses: null });
  });

  it('answers 404 for an unknown certification', async () => {
    getCertification.mockRejectedValue(new ApiError(404, 'no'));

    await expect(run()).rejects.toMatchObject({ status: 404 });
  });
});
