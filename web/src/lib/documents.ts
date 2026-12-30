import type { PluginSummary, SessionEvent } from '../types';
import { parseArgs } from './format.ts';

/** A file shown beside a chat by a plugin's page. */
export interface OpenDocument {
  path: string;
  name: string;
}

export const baseName = (path: string) => path.split(/[\\/]/).pop() ?? path;

/** The enabled plugin whose page shows files with this name, if there is one. Matches compound extensions like .deck.html first. */
export function openerFor(plugins: PluginSummary[], name: string): PluginSummary | undefined {
  const lower = name.toLowerCase();
  if (lower.endsWith('.deck.html')) {
    const compound = plugins.find((p) => p.enabled && p.has_ui && p.opens?.includes('.deck.html'));
    if (compound) return compound;
  }
  const dot = lower.lastIndexOf('.');
  if (dot < 0) return undefined;
  const ext = lower.slice(dot);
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

/** The file that a finished tool call was about: the one it showed or changed, or the one its arguments name. */
export function calledFile(args: Record<string, any>, result: SessionEvent | undefined): string {
  if (!result || result.payload?.is_error) return '';
  const path = result.payload?.shown ?? result.payload?.change?.path ?? args.path ?? args.arguments?.path;
  return typeof path === 'string' ? path : '';
}

/** The files that a session is known to have to do with, the latest first. */
export function sessionFiles(events: SessionEvent[]): string[] {
  const calls = new Map<string, string>();
  const files: string[] = [];
  for (const { kind, payload: p } of events) {
    if (kind === 'tool/call') calls.set(p?.tool_call_id, p?.arguments);
    else if (kind === 'file/edit' && typeof p?.path === 'string') files.push(p.path);
    else if (kind === 'user/message') files.push(...(p?.attachments ?? []).map((a: { path?: string }) => a.path).filter(Boolean));
  }
  for (const ev of events) {
    if (ev.kind === 'tool/result') files.push(calledFile(parseArgs(calls.get(ev.payload?.tool_call_id)), ev));
  }
  return [...new Set(files.filter(Boolean).reverse())];
}

/** Whether a file is a Markdown document that Chaski renders natively in the sidebar without a plugin. */
export function isMarkdownFile(name: string): boolean {
  const lower = name.toLowerCase();
  return lower.endsWith('.md') || lower.endsWith('.markdown') || lower.endsWith('.mdown') || lower.endsWith('.mkd');
}

/** Whether a file can be opened in the chat sidebar (by an enabled plugin or the built-in Markdown viewer). */
export function canOpenDocument(plugins: PluginSummary[], name: string): boolean {
  return Boolean(openerFor(plugins, name)) || isMarkdownFile(name);
}

/** A plain-language label for common document types, for tooltips and starter UI. */
export function fileKindLabel(name: string): string {
  const lower = name.toLowerCase();
  if (lower.endsWith('.deck.html')) return 'Presentation';
  const dot = lower.lastIndexOf('.');
  const ext = dot >= 0 ? lower.slice(dot + 1) : '';
  switch (ext) {
    case 'pdf': return 'PDF document';
    case 'doc': case 'docx': case 'odt': case 'ott': case 'rtf': return 'Word document';
    case 'xls': case 'xlsx': case 'xlsm': case 'xlsb': case 'ods': case 'ots': case 'csv': case 'tsv': return 'Spreadsheet';
    case 'ppt': case 'pptx': case 'odp': case 'otp': return 'Presentation';
    case 'odg': return 'Drawing';
    case 'odf': return 'Formula';
    case 'md': case 'markdown': case 'mdown': case 'mkd': return 'Markdown document';
    default: return '';
  }
}

/** The file that a name in a message stands for, if the session has one like it. */
export function namedFile(files: string[], name: string): string | undefined {
  const plain = (path: string) => path.replace(/\\/g, '/').replace(/^\.\//, '');
  const wanted = plain(name.trim());
  return wanted ? files.find((f) => plain(f) === wanted || plain(f).endsWith(`/${wanted}`)) : undefined;
}
