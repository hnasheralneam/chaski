import type { Telemetry } from '../types';

export function duration(ms: number): string {
  if (ms < 1000) return `${Math.max(0, Math.round(ms))}ms`;
  const s = ms / 1000;
  if (s < 10) return `${s.toFixed(1)}s`;
  if (s < 60) return `${Math.round(s)}s`;
  const whole = Math.round(s);
  return `${Math.floor(whole / 60)}m ${whole % 60}s`;
}

export function compactNumber(n: number): string {
  if (n < 1000) return String(n);
  return n < 100_000 ? `${(n / 1000).toFixed(1)}k` : `${Math.round(n / 1000)}k`;
}

export function dayGroup(iso: string, now = new Date()): string {
  const start = new Date(now.getFullYear(), now.getMonth(), now.getDate()).getTime();
  const t = new Date(iso).getTime();
  if (t >= start) return 'Today';
  if (t >= start - 86_400_000) return 'Yesterday';
  if (t >= start - 7 * 86_400_000) return 'Previous 7 days';
  return 'Older';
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

const SUMMARY_KEYS = ['command', 'path', 'pattern', 'query', 'url', 'slug', 'task', 'prompt', 'job_id', 'session_id'];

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
  const key = SUMMARY_KEYS.find((k) => typeof args[k] === 'string' && args[k]);
  if (!key) return '';
  const text = String(args[key]).split('\n')[0];
  return workspace ? text.split(`${workspace}/`).join('') : text;
}
