import type { OpenDocument } from './documents';

/** Something shown beside a session. A site without an ID is the one the session published last. */
export type Panel = { kind: 'document'; document: OpenDocument } | { kind: 'site'; siteId: string | null } | { kind: 'desktop' } | { kind: 'plugin'; id: string };

/** What was last beside a session, if anything, and whether it was still open. */
export interface SavedPanel {
  panel: Panel | null;
  open: boolean;
}

const KEY = 'chaski-panels';
/** Sessions remembered, those left longest ago going first. */
const MAX_SAVED = 200;

type Saved = Record<string, SavedPanel & { at: number }>;

function read(): Saved {
  try {
    const saved = JSON.parse(localStorage.getItem(KEY) ?? '{}');
    return saved && typeof saved === 'object' ? saved : {};
  } catch {
    return {};
  }
}

/** Whether two panel descriptors refer to the same panel. */
export function samePanel(a: Panel | null, b: Panel | null): boolean {
  if (a === b) return true;
  if (!a || !b || a.kind !== b.kind) return false;
  switch (a.kind) {
    case 'desktop': return true;
    case 'plugin': return b.kind === 'plugin' && a.id === b.id;
    case 'site': return b.kind === 'site' && a.siteId === b.siteId;
    case 'document': return b.kind === 'document' && a.document.path === b.document.path && a.document.name === b.document.name;
  }
}

/** What was beside a session in this browser, or undefined for a session not seen yet. */
export function savedPanel(sessionId: string): SavedPanel | undefined {
  return read()[sessionId];
}

export function savePanel(sessionId: string, saved: SavedPanel) {
  try {
    const all = Object.entries({ ...read(), [sessionId]: { ...saved, at: Date.now() } });
    localStorage.setItem(KEY, JSON.stringify(Object.fromEntries(all.sort((a, b) => b[1].at - a[1].at).slice(0, MAX_SAVED))));
  } catch { /* storage is off or full: the panel is then not remembered */ }
}
