import type { PluginSummary, SessionEvent } from '../types';

/** What a tool opened a plugin's panel with. */
export interface PanelCall {
  plugin: string;
  args: Record<string, unknown>;
  seq: number;
}

/** The enabled plugins whose page can be opened beside a chat. */
export const panelPlugins = (plugins: PluginSummary[]) => plugins.filter((p) => p.enabled && p.has_ui && p.panel);

/** The last call that opened a panel: that of one plugin, or of any that can still be shown. */
export function lastPanelCall(events: SessionEvent[], plugins: PluginSummary[], id?: string): PanelCall | null {
  const shown = new Set(panelPlugins(plugins).map((p) => p.id));
  for (let i = events.length - 1; i >= 0; i--) {
    const call = events[i].kind === 'tool/result' ? events[i].payload?.panel : undefined;
    if (call && shown.has(call.plugin) && (!id || call.plugin === id)) return { plugin: call.plugin, args: call.args ?? {}, seq: events[i].seq };
  }
  return null;
}
