import assert from 'node:assert/strict';
import { test } from 'node:test';
import { pluginDoc, pluginPolicy } from '../src/lib/pluginDoc.ts';
import { parseRoute } from '../src/lib/route.ts';
import { rebase, toDraft, toSettings, type Settings } from '../src/lib/settings.ts';

const settings: Settings = {
  fallbacks: [],
  models: { main: { endpoint: '', model: 'big', context_window: 0, text_only: false } },
  default_alias: 'main', claude_code_gateway: true, codex_gateway: false, coding_agent_model_alias: 'main', auto_title_mode: 'off', max_steps: 100, auto_continue: false, compaction_threshold: 0.75,
  keep_recent: 0.16, max_subagents: 4, prune_min_bytes: 2048, searxng_url: '', firecrawl_url: '', approvals: [], auto_memory: true, show_thinking: false,
};

test('settings survive a round trip through the form', () => {
  assert.deepEqual(toSettings(toDraft(settings)), settings);
});

test('rebase keeps local edits and takes the rest', () => {
  const saved = toDraft(settings);
  const draft = { ...saved, maxSteps: '77' };
  const next = toDraft({ ...settings, max_steps: 50, keep_recent: 0.2 });
  const got = rebase(draft, saved, next);
  assert.equal(got.maxSteps, '77');
  assert.equal(got.keepPct, '20');
});

test('routes', () => {
  assert.deepEqual(parseRoute('#/plugin/deck'), { view: 'plugin', sessionId: null, pluginId: 'deck' });
  assert.equal(parseRoute('#/plugin/%E0%A4%A').pluginId, '%E0%A4%A');
  assert.equal(parseRoute('#/plugin').view, 'chat');
  assert.equal(parseRoute('#/plugin/').sessionId, null);
  assert.equal(parseRoute('#/chat/abc').sessionId, 'abc');
  assert.equal(parseRoute('#/usage').view, 'usage');
  assert.equal(parseRoute('').view, 'chat');
});

test('a plugin page connects only to approved addresses', () => {
  assert.match(pluginPolicy([]), /connect-src 'none';/);
  assert.match(pluginPolicy(['wss://desk.local:6080', 'https://a.example']), /connect-src wss:\/\/desk\.local:6080 https:\/\/a\.example;/);
  for (const bad of ['*', 'https://*', 'https://a.example; script-src *', 'https://a.example/x', 'https://a.example"', "'self'", 'https:', '', 'https://a.example\nhttps://b.example']) {
    assert.equal(pluginPolicy([bad]), pluginPolicy([]), bad);
  }
  const rest = (policy: string) => policy.replace(/connect-src [^;]*;/, '');
  assert.equal(rest(pluginPolicy(['wss://desk.local'])), rest(pluginPolicy([])));
});

test('nothing in a plugin page comes before its policy', () => {
  const colors = new Proxy({}, { get: () => '#000000' }) as Parameters<typeof pluginDoc>[3];
  for (const html of ['<p>hi</p>', '<!-- <head> --><html><head></head></html>', '<!doctype html><script>x</script><head>', "a $& $1 $' b"]) {
    const doc = pluginDoc(html, 'f1', 'dark', colors);
    assert.ok(doc.indexOf('Content-Security-Policy') < doc.indexOf(html), html);
    assert.ok(doc.endsWith(html), html);
  }
});
