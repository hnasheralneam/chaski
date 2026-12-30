export const SESSION_SIDEBAR_KEY = 'chaski-session-sidebar-width';
export const SESSION_SIDEBAR_DEFAULT = 280;
export const SESSION_SIDEBAR_MIN = 200;
export const SESSION_SIDEBAR_MAX = 520;

export const RIGHT_SIDEBAR_KEY = 'chaski-side-panel-width';
export const RIGHT_SIDEBAR_MIN = 280;
export const RIGHT_SIDEBAR_MAX = 1200;

export function clampWidth(width: number, min: number, max: number): number {
  const safeMax = Math.max(min, max);
  if (!Number.isFinite(width)) return min;
  return Math.round(Math.min(safeMax, Math.max(min, width)));
}

export function readSidebarWidth(key: string, min: number, max: number): number | null {
  try {
    const raw = localStorage.getItem(key);
    if (raw === null) return null;
    const parsed = Number(raw);
    if (!Number.isFinite(parsed) || parsed <= 0) return null;
    return clampWidth(parsed, min, max);
  } catch {
    return null;
  }
}

export function saveSidebarWidth(key: string, width: number | null): void {
  try {
    if (width === null) localStorage.removeItem(key);
    else localStorage.setItem(key, String(Math.round(width)));
  } catch {
    /* storage is off or full: width applies until the page closes */
  }
}
