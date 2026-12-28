const WIKI_REF_RE = /(?:\[\[([a-z0-9_-]+(?:\/[a-z0-9_-]+)?)\]\]|wiki:([a-z0-9_-]+(?:\/[a-z0-9_-]+)?))/gi;

export function extractWikiRefs(text: string): string[] {
  const refs = new Set<string>();
  for (const m of text.matchAll(WIKI_REF_RE)) {
    const slug = (m[1] || m[2] || '').trim();
    if (slug) refs.add(slug);
  }
  return [...refs];
}

const SITE_URL_RE = /https?:\/\/sites\.[a-z0-9.-]+\/[^\s)>"]+|\/s\/[a-z0-9][a-z0-9-]{0,48}[a-z0-9]\/?/gi;

export function extractSiteUrls(text: string): string[] {
  const urls = new Set<string>();
  for (const m of text.matchAll(SITE_URL_RE)) {
    const u = m[0].trim();
    if (u) urls.add(u);
  }
  return [...urls];
}

export function parseGroupHash(hash: string): [string, string, string] {
  const parts = hash.split('/').slice(2).map((p) => {
    try { return decodeURIComponent(p); } catch { return ''; }
  });
  return [parts[0] || '', parts[1] || '', parts[2] || ''];
}

export function slugifyChannel(raw: string): string {
  return raw
    .toLowerCase()
    .trim()
    .replace(/^#+/, '')
    .replace(/\s+/g, '-')
    .replace(/[^a-z0-9_-]/g, '')
    .replace(/-{2,}/g, '-')
    .replace(/^[-_]+|[-_]+$/g, '')
    .slice(0, 48);
}

const dayFormatter = new Intl.DateTimeFormat(undefined, { month: 'short', day: 'numeric' });
const dayYearFormatter = new Intl.DateTimeFormat(undefined, { month: 'short', day: 'numeric', year: 'numeric' });
const timeFormatter = new Intl.DateTimeFormat(undefined, { hour: '2-digit', minute: '2-digit' });

export function formatDayLabel(iso: string): string {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '';
  const now = new Date();
  const today = new Date(now.getFullYear(), now.getMonth(), now.getDate()).getTime();
  const day = new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime();
  const diff = Math.round((today - day) / 86_400_000);
  if (diff === 0) return 'Today';
  if (diff === 1) return 'Yesterday';
  return (d.getFullYear() !== now.getFullYear() ? dayYearFormatter : dayFormatter).format(d);
}

export function formatTime(iso: string): string {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '';
  return timeFormatter.format(d);
}

export function sameDay(a: string, b: string): boolean {
  const da = new Date(a);
  const db = new Date(b);
  return da.getFullYear() === db.getFullYear() && da.getMonth() === db.getMonth() && da.getDate() === db.getDate();
}

export function withinMinutes(a: string, b: string, mins: number): boolean {
  const diff = Math.abs(new Date(b).getTime() - new Date(a).getTime());
  return !Number.isNaN(diff) && diff <= mins * 60_000;
}

export function statusColor(status?: string): string {
  return status === 'connected'
    ? 'success.main'
    : status === 'error'
      ? 'error.main'
      : status === 'connecting'
        ? 'warning.main'
        : 'text.disabled';
}
