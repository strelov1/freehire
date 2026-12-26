import { afterEach, expect, it, vi } from 'vitest';
import { localStore, sessionStore } from './browserStorage';

const STORES = [
  ['localStorage', localStore],
  ['sessionStorage', sessionStore],
] as const;

afterEach(() => {
  vi.unstubAllGlobals();
  for (const [name] of STORES) Reflect.deleteProperty(globalThis, name);
});

it.each(STORES)('hands over %s', (name, store) => {
  const storage = { getItem: () => null };
  vi.stubGlobal(name, storage);
  expect(store()).toBe(storage);
});

it.each(STORES)('answers undefined where there is no %s (the server)', (_name, store) => {
  expect(store()).toBeUndefined();
});

it.each(STORES)('answers undefined where merely reading %s throws (site data blocked)', (name, store) => {
  Object.defineProperty(globalThis, name, {
    configurable: true,
    get() {
      throw new DOMException('Access is denied for this document.', 'SecurityError');
    },
  });
  expect(store()).toBeUndefined();
});
