import { render } from '@testing-library/svelte';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import ApplyGate from './ApplyGate.svelte';

// The dialog's chunk does not load: offline, or a deploy swapped it away.
vi.mock('./ApplyGateDialog.svelte', () => {
  throw new Error('offline');
});
const { promptSignIn } = vi.hoisted(() => ({ promptSignIn: vi.fn() }));
vi.mock('#lib/signin.js', () => ({ promptSignIn }));
vi.mock('#lib/analytics.js', () => ({ track: vi.fn() }));

const url = 'https://example.test/apply';

describe('ApplyGate without its dialog', () => {
  beforeEach(() => {
    promptSignIn.mockClear();
    vi.stubGlobal('open', vi.fn());
  });

  it('opens the posting instead', async () => {
    const onclose = vi.fn();
    render(ApplyGate, { show: true, company: 'Acme', url, onclose });
    await vi.waitFor(() => expect(onclose).toHaveBeenCalled());
    expect(window.open).toHaveBeenCalledWith(url, '_blank', 'noopener,noreferrer');
    expect(promptSignIn).not.toHaveBeenCalled();
  });

  it('asks a vacancy published here to sign in', async () => {
    render(ApplyGate, { show: true, company: 'Acme', directApply: true, url: '', onclose: vi.fn() });
    await vi.waitFor(() => expect(promptSignIn).toHaveBeenCalled());
    expect(window.open).not.toHaveBeenCalled();
  });
});
