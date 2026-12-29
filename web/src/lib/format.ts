import type { Telemetry } from '../types';

export function duration(ms: number): string {
  if (ms < 1000) return `${Math.max(0, Math.round(ms))}ms`;
  const s = ms / 1000;
  if (s < 10) return `${s.toFixed(1)}s`;
  if (s < 60) return `${Math.round(s)}s`;
  return clockTime(Math.round(s) * 1000);
}

/** A running clock in whole seconds, so that it ticks evenly. */
export function clockTime(ms: number): string {
  const s = Math.max(0, Math.floor(ms / 1000));
  const [d, h, m] = [Math.floor(s / 86_400), Math.floor(s / 3600) % 24, Math.floor(s / 60) % 60];
  return d ? `${d}d ${h}h` : h ? `${h}h ${m}m` : m ? `${m}m ${s % 60}s` : `${s}s`;
}

export const plural = (n: number, word: string) => `${n} ${word}${n === 1 ? '' : 's'}`;

export function compactNumber(n: number): string {
  if (n < 1000) return String(n);
  if (n >= 999_500) return `${(n / 1_000_000).toFixed(n < 99_500_000 ? 1 : 0)}M`;
  return n < 99_950 ? `${(n / 1000).toFixed(1).replace('.0', '')}k` : `${Math.round(n / 1000)}k`;
}

export function dayGroup(iso: string, now = new Date()): string {
  const start = new Date(now.getFullYear(), now.getMonth(), now.getDate()).getTime();
  const t = new Date(iso).getTime();
  if (t >= start) return 'Today';
  if (t >= start - 86_400_000) return 'Yesterday';
  if (t >= start - 7 * 86_400_000) return 'Previous 7 days';
  return 'Older';
}

// Building a formatter is slow; using one is not.
const hourMinute = new Intl.DateTimeFormat([], { hour: '2-digit', minute: '2-digit' });
const monthDay = new Intl.DateTimeFormat([], { month: 'short', day: 'numeric' });

/** A clock time, with the date when it is not today. */
export function clock(iso: string): string {
  const d = new Date(iso);
  const time = hourMinute.format(d);
  return d.toDateString() === new Date().toDateString() ? time : `${monthDay.format(d)}, ${time}`;
}

/** How long ago something was, in one word or two. */
export function ago(iso: string, now = Date.now()): string {
  const min = Math.floor((now - Date.parse(iso)) / 60_000);
  if (min < 1) return 'just now';
  if (min < 60) return `${min} min ago`;
  if (min < 24 * 60) return `${Math.floor(min / 60)} h ago`;
  const days = Math.floor(min / (24 * 60));
  return days === 1 ? 'yesterday' : days < 30 ? `${days} days ago` : monthDay.format(new Date(iso));
}

export function shortPath(path: string, workspace = ''): string {
  return workspace && path.startsWith(`${workspace}/`) ? path.slice(workspace.length + 1) : path;
}

export function telemetryParts(t?: Telemetry): string[] {
  if (!t || (!t.prompt_tokens && !t.completion_tokens)) return [];
  const cached = t.prompt_tokens > 0 ? Math.round((t.cached_tokens / t.prompt_tokens) * 100) : 0;
  return [
    `TTFT ${duration(t.ttft_ms)}`,
    `${cached}% cached`,
    `prefill ${compactNumber(Math.round(t.prefill_tps))} tok/s`,
    `decode ${Math.round(t.decode_tps)} tok/s`,
  ];
}

const SUMMARY_KEYS = ['command', 'description', 'path', 'pattern', 'query', 'url', 'slug', 'task', 'prompt', 'title', 'action', 'job_id', 'session_id', 'tool', 'reason'];

export function parseArgs(raw: unknown): Record<string, any> {
  if (raw && typeof raw === 'object') return raw as Record<string, any>;
  try {
    const v = JSON.parse(String(raw || '{}'));
    return v && typeof v === 'object' ? v : {};
  } catch {
    return {};
  }
}

export function summarizeArgs(args: Record<string, any>, workspace: string): string {
  if (Array.isArray(args.todos)) return `${args.todos.filter((t) => t?.status === 'completed').length} of ${args.todos.length} done`;
  if (Array.isArray(args.questions) && args.questions.length > 0) {
    const first = String(args.questions[0]?.question ?? '').split('\n')[0];
    return args.questions.length > 1 ? `${first} (+${args.questions.length - 1} more)` : first;
  }
  const key = SUMMARY_KEYS.find((k) => typeof args[k] === 'string' && args[k]);
  if (!key) return Array.isArray(args.describe) ? `describe ${args.describe.join(', ')}` : '';
  const text = String(args[key]).split('\n')[0];
  return workspace ? text.split(`${workspace}/`).join('') : text;
}
