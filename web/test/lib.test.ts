import assert from 'node:assert/strict';
import { test } from 'node:test';
import { pluginDoc, pluginPolicy } from '../src/lib/pluginDoc.ts';
import { fileKindLabel, openerFor } from '../src/lib/documents.ts';
import { isFailed, isUnread, isWorking, recentProjects, waitingOnUser } from '../src/lib/projects.ts';
import { parseRoute } from '../src/lib/route.ts';
import { filterSettingsSections, rebase, toDraft, toSettings, type Settings } from '../src/lib/settings.ts';
import type { Session } from '../src/types.ts';

const session = (fields: Partial<Session>): Session => ({ id: 's', title: '', model_alias: '', workspace_path: '/w', last_seq: 1, status: 'idle', created_at: '', updated_at: '', effort: '', approval: 'ask', ...fields } as Session);

test('a session is read or unread by instant, however its times are written', () => {
  // The server sends microseconds; opening a session stores a time with milliseconds.
  assert.equal(isUnread(session({ updated_at: '2026-12-25T20:00:00.124300Z', seen_at: '2026-12-25T20:00:00.123Z' })), true);
  assert.equal(isUnread(session({ updated_at: '2026-12-25T20:00:00.123400Z', seen_at: '2026-12-25T20:00:00.124Z' })), false);
  // Within one millisecond is the same moment, whichever precision each side has.
  assert.equal(isUnread(session({ updated_at: '2026-12-25T20:00:00.123400Z', seen_at: '2026-12-25T20:00:00.123Z' })), false);
  // A server in another zone used to send its own offset.
  assert.equal(isUnread(session({ updated_at: '2026-12-25T21:00:00.5+01:00', seen_at: '2026-12-25T20:00:00.750Z' })), false);
  assert.equal(isUnread(session({ updated_at: '2026-12-25T21:00:01+01:00', seen_at: '2026-12-25T20:00:00.750Z' })), true);
  assert.equal(isUnread(session({ updated_at: '2026-12-25T20:00:00.123400Z' })), true);
  assert.equal(isUnread(session({ updated_at: '2026-12-25T20:00:00.123400Z', last_seq: 0 })), false);
});

test('recent projects are ordered by instant, not by the text of their times', () => {
  const a = session({ workspace_path: '/a', updated_at: '2026-12-25T20:00:00.5Z' });
  const b = session({ workspace_path: '/b', updated_at: '2026-12-25T20:00:01Z' });
  const c = session({ workspace_path: '/c', updated_at: '2026-12-25T21:00:00+01:00' }); // 20:00:00Z, the oldest
  assert.deepEqual(recentProjects([b, a, c]).map((p) => p.path), ['/b', '/a', '/c']);
});

const settings: Settings = {
  fallbacks: [],
  models: { main: { endpoint: '', model: 'big', context_window: 0, text_only: false } },
  default_alias: 'main', claude_code_gateway: true, codex_gateway: false, coding_agent_model_alias: 'main', auto_title_mode: 'off', max_steps: 100, step_check: 'off', auto_continue: false, compaction_threshold: 0.75,
  keep_recent: 0.16, max_subagents: 4, prune_min_bytes: 2048, searxng_url: '', firecrawl_url: '', approvals: [], auto_memory: true, sites_enabled: true, auto_resume: true, show_thinking: false,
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

test('filterSettingsSections matches titles and keywords across terms', () => {
  const sections = ['Appearance', 'Models', 'Compaction', 'Web access'] as const;
  const text = {
    Appearance: 'theme dark light backdrop',
    Models: 'endpoints openai claude fallback',
    Compaction: 'summarize context threshold',
    'Web access': 'searxng firecrawl',
  };
  assert.deepEqual(filterSettingsSections(sections, '   ', text), [...sections]);
  assert.deepEqual(filterSettingsSections(sections, 'dark theme', text), ['Appearance']);
  assert.deepEqual(filterSettingsSections(sections, 'SEARXNG', text), ['Web access']);
  assert.deepEqual(filterSettingsSections(sections, 'openai fallback', text), ['Models']);
  assert.deepEqual(filterSettingsSections(sections, 'nonexistent', text), []);
});

test('a session waits for the user by its status or through a subagent', () => {
  const session = (id: string, status: string) => ({ id, status }) as Parameters<ReturnType<typeof waitingOnUser>>[0];
  const waits = waitingOnUser([{ root_id: 'main' }] as Parameters<typeof waitingOnUser>[0]);
  assert.equal(waits(session('main', 'running')), true);
  assert.equal(waits(session('other', 'waiting')), true);
  assert.equal(waits(session('other', 'running')), false);
});

test('a session is at work while only its subagents are', () => {
  assert.equal(isWorking(session({})), false);
  assert.equal(isWorking(session({ status: 'running' })), true);
  assert.equal(isWorking(session({ subagents_working: true })), true);
});

test('compound .deck.html extension matches office plugin and presentation label', () => {
  const plugins = [{ id: 'office', name: 'Office', enabled: true, has_ui: true, opens: ['.deck.html', '.pptx'] }] as Parameters<typeof openerFor>[0];
  assert.equal(openerFor(plugins, 'Keynote.deck.html')?.id, 'office');
  assert.equal(openerFor(plugins, 'plain.html'), undefined);
  assert.equal(fileKindLabel('Keynote.deck.html'), 'Presentation');
});

test('allowSandboxedFrames only relaxes frame-src when explicitly requested', () => {
  assert.match(pluginPolicy([], [], false), /frame-src 'none';/);
  assert.match(pluginPolicy([], [], true), /frame-src blob: data:;/);
});

test('a session is failed only when idle and its last turn failed', () => {
  assert.equal(isFailed(session({})), false);
  assert.equal(isFailed(session({ last_outcome: 'ok' })), false);
  assert.equal(isFailed(session({ last_outcome: 'failed' })), true);
  assert.equal(isFailed(session({ last_outcome: 'failed', status: 'running' })), false);
  assert.equal(isFailed(session({ last_outcome: 'failed', subagents_working: true })), false);
});
