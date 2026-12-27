import type { PluginSummary, SessionEvent } from '../types';

export const DESKTOP_PLUGIN_ID = 'desktop';

/** Matches the desktop plugin's MCP tool in both gateway (`mcp__desktop`) and expanded (`mcp__desktop__*`) forms. */
export function isDesktopToolName(name: string | undefined): boolean {
  return name === 'mcp__desktop' || Boolean(name?.startsWith('mcp__desktop__'));
}

export interface DesktopUsage {
  used: boolean;
  /** True while at least one desktop MCP call has not received its result yet. */
  active: boolean;
  /** Sequence number of the most recent desktop MCP tool call, or 0 if none. */
  lastSeq: number;
}

/** Inspects active session events to report whether and how recently the desktop MCP was used. */
export function desktopUsage(events: SessionEvent[]): DesktopUsage {
  let used = false;
  let lastSeq = 0;
  const open = new Set<string>();
  for (const ev of events) {
    if (ev.kind === 'tool/call' && isDesktopToolName(ev.payload?.name)) {
      used = true;
      lastSeq = Math.max(lastSeq, ev.seq);
      if (ev.payload?.tool_call_id) open.add(ev.payload.tool_call_id);
    } else if (ev.kind === 'tool/result' && ev.payload?.tool_call_id) {
      open.delete(ev.payload.tool_call_id);
    }
  }
  return { used, active: open.size > 0, lastSeq };
}

/** Returns the desktop plugin when it is enabled and provides a viewer UI. */
export function findDesktopPlugin(plugins: PluginSummary[]): PluginSummary | undefined {
  return plugins.find((p) => p.id === DESKTOP_PLUGIN_ID && p.enabled && p.has_ui);
}
