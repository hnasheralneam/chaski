import type { SessionEvent } from '../types';

export interface SiteUsage {
  siteId: string | null;
  lastSeq: number;
}

/** Finds the most recently published site in a session's event stream. */
export function siteUsage(events: SessionEvent[]): SiteUsage {
  let siteId: string | null = null;
  let lastSeq = 0;
  for (const ev of events) {
    if (ev.kind !== 'tool/call' || ev.payload?.name !== 'site_publish') continue;
    const args = ev.payload.arguments;
    let id = '';
    if (typeof args === 'string') {
      try {
        const parsed = JSON.parse(args) as { id?: string };
        id = typeof parsed.id === 'string' ? parsed.id.trim() : '';
      } catch {
        id = '';
      }
    } else if (args && typeof args === 'object') {
      const rec = args as { id?: unknown };
      id = typeof rec.id === 'string' ? rec.id.trim() : '';
    }
    if (id && ev.seq >= lastSeq) {
      siteId = id;
      lastSeq = ev.seq;
    }
  }
  return { siteId, lastSeq };
}
