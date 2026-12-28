import type { SessionEvent, Site } from '../types';
import { parseArgs } from './format.ts';

export interface SiteUsage {
  siteId: string | null;
  /** Sequence number of the result that published it, or 0 if none. */
  lastSeq: number;
}

/** Finds the site a session published last. Only finished calls count, since the site does not exist before. */
export function siteUsage(events: SessionEvent[]): SiteUsage {
  const calls = new Map<string, { name: string; id: string }>();
  let siteId: string | null = null;
  let lastSeq = 0;
  for (const ev of events) {
    const p = ev.payload ?? {};
    if (ev.kind === 'tool/call' && (p.name === 'site_publish' || p.name === 'site_delete')) {
      const id = parseArgs(p.arguments).id;
      if (typeof id === 'string' && id.trim()) calls.set(p.tool_call_id, { name: p.name, id: id.trim().toLowerCase() });
    } else if (ev.kind === 'tool/result') {
      const call = calls.get(p.tool_call_id);
      if (!call || p.is_error || p.interrupted) continue;
      if (call.name === 'site_publish') {
        siteId = call.id;
        lastSeq = ev.seq;
      } else if (call.id === siteId) {
        siteId = null;
      }
    }
  }
  return { siteId, lastSeq };
}

export type SiteFilter = 'all' | 'public' | 'shared';

/** Whether anyone with the link can open the site. A site set to public without hosting has no such link. */
export const isPublic = (site: Site) => Boolean(site.public_url);
export const isShared = (site: Site) => Boolean(site.grants?.length);
export const isUp = (site: Site) => site.status === 'ready' || site.status === 'running';

export function siteStatus(site: Site): string {
  if (isUp(site)) return 'Live';
  return site.status === 'missing' ? 'Files missing' : 'Server stopped';
}

export function filterSites(sites: Site[], query: string, filter: SiteFilter): Site[] {
  const words = query.toLowerCase().split(/\s+/).filter(Boolean);
  return sites.filter((s) => {
    if (filter === 'public' && !isPublic(s)) return false;
    if (filter === 'shared' && !isShared(s)) return false;
    const text = `${s.title} ${s.description} ${s.id}`.toLowerCase();
    return words.every((w) => text.includes(w));
  });
}

/** What to ask for when a site cannot be shown. */
export function fixPrompt(site: Site): string {
  return site.status === 'missing'
    ? `The files of my site “${site.title}” (${site.id}) are missing from ${site.root_dir || 'its folder'}. Find or rebuild them, then publish the site again.`
    : `The server of my site “${site.title}” (${site.id}) is not running on port ${site.port}. Start it again and check that the site loads.`;
}
