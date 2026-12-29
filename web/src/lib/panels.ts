import type { OpenDocument } from './documents';

/** The panel open beside a session. */
export type Panel = { kind: 'document'; document: OpenDocument } | { kind: 'site'; siteId: string | null } | { kind: 'desktop' };

const key = (sessionId: string) => `chaski-panel-${sessionId}`;

/** The panel last open beside a session in this browser tab: null if it was closed, undefined for a session not seen yet. */
export function savedPanel(sessionId: string): Panel | null | undefined {
  try {
    const saved = sessionStorage.getItem(key(sessionId));
    return saved === null ? undefined : JSON.parse(saved);
  } catch {
    return undefined;
  }
}

export function savePanel(sessionId: string, panel: Panel | null) {
  try {
    sessionStorage.setItem(key(sessionId), JSON.stringify(panel));
  } catch { /* storage is off or full: the panel is then not remembered */ }
}
