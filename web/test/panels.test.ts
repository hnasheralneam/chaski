import assert from 'node:assert/strict';
import { test } from 'node:test';
import { samePanel, savePanel, savedPanel } from '../src/lib/panels.ts';

test('the panel of a session is remembered after it is closed, for the latest sessions', (t) => {
  const kept = new Map<string, string>();
  t.mock.timers.enable({ apis: ['Date'] });
  Object.defineProperty(globalThis, 'localStorage', { configurable: true, value: { getItem: (k: string) => kept.get(k) ?? null, setItem: (k: string, v: string) => kept.set(k, v) } });
  assert.equal(savedPanel('s0'), undefined);
  savePanel('s0', { panel: { kind: 'plugin', id: 'video' }, open: false });
  assert.deepEqual(savedPanel('s0')?.panel, { kind: 'plugin', id: 'video' });
  assert.equal(savedPanel('s0')?.open, false);
  for (let i = 1; i <= 200; i++) {
    t.mock.timers.tick(1);
    savePanel(`s${i}`, { panel: null, open: false });
  }
  assert.equal(savedPanel('s0'), undefined);
  assert.equal(savedPanel('s1')?.open, false);
  kept.set('chaski-panels', 'broken');
  assert.equal(savedPanel('s1'), undefined);
});

test('samePanel compares panels by value', () => {
  assert.equal(samePanel(null, null), true);
  assert.equal(samePanel(null, { kind: 'desktop' }), false);
  assert.equal(samePanel({ kind: 'desktop' }, { kind: 'desktop' }), true);
  assert.equal(samePanel({ kind: 'plugin', id: 'office' }, { kind: 'plugin', id: 'office' }), true);
  assert.equal(samePanel({ kind: 'plugin', id: 'office' }, { kind: 'plugin', id: 'video' }), false);
  assert.equal(samePanel({ kind: 'site', siteId: 'a' }, { kind: 'site', siteId: 'a' }), true);
  assert.equal(samePanel({ kind: 'site', siteId: null }, { kind: 'site', siteId: 'a' }), false);
  assert.equal(
    samePanel({ kind: 'document', document: { path: '/a.pptx', name: 'a.pptx' } }, { kind: 'document', document: { path: '/a.pptx', name: 'a.pptx' } }),
    true,
  );
  assert.equal(
    samePanel({ kind: 'document', document: { path: '/a.pptx', name: 'a.pptx' } }, { kind: 'document', document: { path: '/b.pptx', name: 'b.pptx' } }),
    false,
  );
});
