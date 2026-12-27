import assert from 'node:assert/strict';
import { test } from 'node:test';
import { desktopUsage, findDesktopPlugin, isDesktopToolName } from '../src/lib/desktop.ts';
import type { PluginSummary, SessionEvent } from '../src/types.ts';

const ev = (seq: number, kind: string, payload: Record<string, unknown>): SessionEvent => ({
  seq,
  session_id: 's1',
  kind,
  payload,
  created_at: '2026-12-27T00:00:00Z',
});

test('isDesktopToolName matches gateway and expanded desktop MCP tool names', () => {
  assert.equal(isDesktopToolName('mcp__desktop'), true);
  assert.equal(isDesktopToolName('mcp__desktop__screenshot'), true);
  assert.equal(isDesktopToolName('mcp__desktop__click'), true);
  assert.equal(isDesktopToolName('mcp__desktop_other'), false);
  assert.equal(isDesktopToolName('mcp__browser__open'), false);
  assert.equal(isDesktopToolName('bash'), false);
  assert.equal(isDesktopToolName(undefined), false);
});

test('desktopUsage tracks used, active in-flight calls, and lastSeq', () => {
  assert.deepEqual(desktopUsage([]), { used: false, active: false, lastSeq: 0 });
  assert.deepEqual(
    desktopUsage([
      ev(1, 'tool/call', { name: 'mcp__browser__open', tool_call_id: 'c0' }),
      ev(2, 'tool/result', { tool_call_id: 'c0' }),
    ]),
    { used: false, active: false, lastSeq: 0 },
  );

  const inFlight = [
    ev(1, 'tool/call', { name: 'mcp__desktop', tool_call_id: 'c1' }),
    ev(2, 'tool/result', { tool_call_id: 'c1' }),
    ev(5, 'tool/call', { name: 'mcp__desktop__click', tool_call_id: 'c2' }),
  ];
  assert.deepEqual(desktopUsage(inFlight), { used: true, active: true, lastSeq: 5 });

  const done = [...inFlight, ev(6, 'tool/result', { tool_call_id: 'c2' })];
  assert.deepEqual(desktopUsage(done), { used: true, active: false, lastSeq: 5 });
});

test('findDesktopPlugin requires enabled desktop plugin with UI', () => {
  const base = { id: 'desktop', name: 'Desktop', description: '', enabled: true, has_ui: true } as PluginSummary;
  assert.equal(findDesktopPlugin([base])?.id, 'desktop');
  assert.equal(findDesktopPlugin([{ ...base, enabled: false }]), undefined);
  assert.equal(findDesktopPlugin([{ ...base, has_ui: false }]), undefined);
  assert.equal(findDesktopPlugin([{ ...base, id: 'other' }]), undefined);
});
