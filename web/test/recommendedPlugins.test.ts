import assert from 'node:assert/strict';
import test from 'node:test';
import { recommendedPlugins } from '../src/lib/recommendedPlugins.ts';
import type { PluginCatalogEntry } from '../src/types.ts';

const entry = (id: string) => ({ id, name: id }) as PluginCatalogEntry;
const ids = (catalog: string[], managed: boolean) => recommendedPlugins(catalog.map(entry), managed).map((p) => p.entry.id);

test('setup recommends the core plugins that are published, most useful first', () => {
  assert.deepEqual(ids(['desktop', 'office', 'playwright', 'qa-tester'], false), ['office', 'desktop', 'playwright']);
  assert.deepEqual(ids(['qa-tester'], false), []);
});

test('a managed workspace is only offered plugins that work by themselves', () => {
  assert.deepEqual(ids(['desktop', 'office', 'playwright'], true), ['office']);
});
