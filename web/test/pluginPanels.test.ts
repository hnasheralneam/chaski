import assert from 'node:assert/strict';
import { test } from 'node:test';
import { pluginDoc } from '../src/lib/pluginDoc.ts';
import { lastPanelCall, panelPlugins } from '../src/lib/pluginPanels.ts';
import type { PluginSummary, SessionEvent } from '../src/types.ts';

const palette = { id: 'palette', enabled: true, has_ui: true, panel: true } as PluginSummary;
const video = { ...palette, id: 'video' };
const opened = (seq: number, plugin: string, args?: object) => ({ seq, kind: 'tool/result', payload: { panel: { plugin, args } } }) as unknown as SessionEvent;

test('only enabled plugins that ask for a panel have one', () => {
  assert.deepEqual(panelPlugins([palette, { ...video, enabled: false }, { ...video, panel: false }]).map((p) => p.id), ['palette']);
});

test('a panel gets the arguments of the last call that opened it', () => {
  const events = [opened(1, 'video', { at: 3 }), opened(2, 'palette', { colors: ['red'] }), opened(3, 'gone')];
  assert.deepEqual(lastPanelCall(events, [palette, video]), { plugin: 'palette', args: { colors: ['red'] }, seq: 2 });
  assert.deepEqual(lastPanelCall(events, [palette, video], 'video'), { plugin: 'video', args: { at: 3 }, seq: 1 });
  assert.equal(lastPanelCall(events, []), null);
});

test('the arguments cannot break out of the page they are given to', () => {
  const doc = pluginDoc('<p>x</p>', 'f', 'dark', {} as never, [], '', null, '', { session: 's', args: { t: '</script><script>alert(1)' }, seq: 1 });
  assert.equal(doc.includes('</script><script>alert'), false);
});
