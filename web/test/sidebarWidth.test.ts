import assert from 'node:assert/strict';
import { test } from 'node:test';
import { clampWidth, readSidebarWidth, saveSidebarWidth } from '../src/lib/sidebarWidth.ts';

test('clampWidth bounds widths cleanly and rounds decimals', () => {
  assert.equal(clampWidth(150, 200, 500), 200);
  assert.equal(clampWidth(650, 200, 500), 500);
  assert.equal(clampWidth(333.7, 200, 500), 334);
  assert.equal(clampWidth(Number.NaN, 200, 500), 200);
  assert.equal(clampWidth(400, 300, 200), 300);
});

test('sidebar widths persist, clamp, and reset cleanly', () => {
  const kept = new Map<string, string>();
  Object.defineProperty(globalThis, 'localStorage', {
    configurable: true,
    value: {
      getItem: (k: string) => kept.get(k) ?? null,
      setItem: (k: string, v: string) => kept.set(k, v),
      removeItem: (k: string) => kept.delete(k),
    },
  });

  const key = 'test-sidebar-width';
  assert.equal(readSidebarWidth(key, 200, 500), null);

  saveSidebarWidth(key, 342.4);
  assert.equal(readSidebarWidth(key, 200, 500), 342);

  kept.set(key, '999');
  assert.equal(readSidebarWidth(key, 200, 500), 500);

  kept.set(key, 'broken');
  assert.equal(readSidebarWidth(key, 200, 500), null);

  kept.set(key, '0');
  assert.equal(readSidebarWidth(key, 200, 500), null);

  saveSidebarWidth(key, null);
  assert.equal(readSidebarWidth(key, 200, 500), null);
});
