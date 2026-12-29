import type { PluginSummary, SessionEvent } from '../types';

/** A file shown beside a chat by a plugin's page. */
export interface OpenDocument {
  path: string;
  name: string;
}

export const baseName = (path: string) => path.split(/[\\/]/).pop() ?? path;

/** The enabled plugin whose page shows files with this name, if there is one. */
export function openerFor(plugins: PluginSummary[], name: string): PluginSummary | undefined {
  const dot = name.lastIndexOf('.');
  if (dot < 0) return undefined;
  const ext = name.slice(dot).toLowerCase();
  return plugins.find((p) => p.enabled && p.has_ui && p.opens?.includes(ext));
}

/** The path that a link in a message names, or an empty string for a web address or a place in the page. */
export function linkedPath(href: string | undefined): string {
  if (!href || href.startsWith('#') || href.startsWith('//')) return '';
  const local = href.replace(/^file:\/\//i, '');
  if (/^[a-z][a-z0-9+.-]*:/i.test(local)) return '';
  try {
    return decodeURIComponent(local);
  } catch {
    return local; // a bare percent sign: the path is meant literally
  }
}

/** The file the agent last showed or changed that a plugin can show, and the sequence number of that event. */
export function lastDocument(events: SessionEvent[], plugins: PluginSummary[]): { path: string; seq: number } | null {
  for (let i = events.length - 1; i >= 0; i--) {
    const result = events[i].kind === 'tool/result' ? events[i].payload : undefined;
    const path = result?.shown ?? result?.change?.path;
    if (typeof path === 'string' && openerFor(plugins, path)) return { path, seq: events[i].seq };
  }
  return null;
}
