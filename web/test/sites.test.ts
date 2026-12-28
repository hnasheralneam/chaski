import assert from 'node:assert/strict';
import { test } from 'node:test';
import { filterSites, siteStatus, siteUsage } from '../src/lib/sites.ts';
import type { SessionEvent, Site } from '../src/types.ts';

const ev = (seq: number, kind: string, payload: Record<string, unknown>): SessionEvent => ({ seq, session_id: 's1', kind, payload, created_at: '2026-12-28T00:00:00Z' });
const call = (seq: number, callId: string, id: string, name = 'site_publish') => ev(seq, 'tool/call', { name, tool_call_id: callId, arguments: JSON.stringify({ id }) });
const result = (seq: number, callId: string, extra = {}) => ev(seq, 'tool/result', { tool_call_id: callId, ...extra });

test('siteUsage waits for a publish to succeed', () => {
  const none = { siteId: null, lastSeq: 0 };
  assert.deepEqual(siteUsage([]), none);
  assert.deepEqual(siteUsage([call(1, 'a', 'demo')]), none);
  assert.deepEqual(siteUsage([call(1, 'a', 'demo'), result(2, 'a', { is_error: true })]), none);
  assert.deepEqual(siteUsage([call(1, 'a', 'demo'), result(2, 'a', { interrupted: true })]), none);
  assert.deepEqual(siteUsage([call(1, 'a', ' Demo '), result(2, 'a')]), { siteId: 'demo', lastSeq: 2 });
});

test('siteUsage follows repeated publishes and deletion', () => {
  const twice = [call(1, 'a', 'demo'), result(2, 'a'), call(3, 'b', 'demo'), result(4, 'b')];
  assert.deepEqual(siteUsage(twice), { siteId: 'demo', lastSeq: 4 });
  const failedLater = [...twice, call(5, 'c', 'other'), result(6, 'c', { is_error: true })];
  assert.deepEqual(siteUsage(failedLater), { siteId: 'demo', lastSeq: 4 });
  const deleted = [...twice, call(5, 'd', 'demo', 'site_delete'), result(6, 'd')];
  assert.equal(siteUsage(deleted).siteId, null);
});

const site = (id: string, extra: Partial<Site> = {}) => ({ id, title: id, description: '', status: 'ready', ...extra }) as Site;

test('filterSites matches words, public links, and shares', () => {
  const sites = [
    site('a', { title: 'Garden planner', public_url: 'https://sites.example.com/a/' }),
    site('b', { title: 'Garden shop', grants: [{ id: 'g' }] as Site['grants'] }),
    site('c', { description: 'Plans meals', visibility: 'public' }),
  ];
  const ids = (q: string, f: 'all' | 'public' | 'shared') => filterSites(sites, q, f).map((s) => s.id).join();
  assert.equal(ids('', 'all'), 'a,b,c');
  assert.equal(ids('garden plan', 'all'), 'a');
  assert.equal(ids('', 'public'), 'a');
  assert.equal(ids('garden', 'shared'), 'b');
});

test('siteStatus is worded for people', () => {
  assert.deepEqual((['ready', 'running', 'missing', 'stopped'] as const).map((status) => siteStatus(site('a', { status }))), ['Live', 'Live', 'Files missing', 'Server stopped']);
});
