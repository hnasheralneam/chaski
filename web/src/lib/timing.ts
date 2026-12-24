export type Repeat = 'once' | 'hourly' | 'daily' | 'weekdays' | 'weekly' | 'monthly' | 'custom';

/** When a task runs, as the form edits it. */
export interface Timing {
  repeat: Repeat;
  /** Local date and time for one-time tasks, as the datetime-local input writes it. */
  at: string;
  /** Local time of day, HH:MM. */
  time: string;
  /** 0 is Sunday. */
  weekday: number;
  monthday: number;
  cron: string;
}

export const DAYS = ['Sunday', 'Monday', 'Tuesday', 'Wednesday', 'Thursday', 'Friday', 'Saturday'];

const pad = (n: number | string) => String(n).padStart(2, '0');

export function localInput(d: Date): string {
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

/** Reads a cron expression into the form, falling back to the raw expression for anything it has no field for. */
export function parseTiming(cron: string, nextRun?: string): Timing {
  const at = nextRun ? new Date(nextRun) : new Date(Date.now() + 3_600_000);
  const base: Timing = { repeat: 'once', at: localInput(at), time: '09:00', weekday: 1, monthday: 1, cron };
  if (!cron) return base;
  const m = /^(\d{1,2}) (\d{1,2}|\*) (\d{1,2}|\*) \* (\*|1-5|[0-6])$/.exec(cron.trim());
  if (!m) return { ...base, repeat: 'custom' };
  const [, min, hour, dom, dow] = m;
  if (hour === '*') return dom === '*' && dow === '*' ? { ...base, repeat: 'hourly', time: `00:${pad(min)}` } : { ...base, repeat: 'custom' };
  const timed = { ...base, time: `${pad(hour)}:${pad(min)}` };
  if (dom !== '*') return dow === '*' ? { ...timed, repeat: 'monthly', monthday: Number(dom) } : { ...base, repeat: 'custom' };
  if (dow === '*') return { ...timed, repeat: 'daily' };
  return dow === '1-5' ? { ...timed, repeat: 'weekdays' } : { ...timed, repeat: 'weekly', weekday: Number(dow) };
}

export function toCron(t: Timing): string {
  const [h, m] = t.time.split(':').map(Number);
  switch (t.repeat) {
    case 'once': return '';
    case 'hourly': return `${m} * * * *`;
    case 'daily': return `${m} ${h} * * *`;
    case 'weekdays': return `${m} ${h} * * 1-5`;
    case 'weekly': return `${m} ${h} * * ${t.weekday}`;
    case 'monthly': return `${m} ${h} ${t.monthday} * *`;
    case 'custom': return t.cron.trim();
  }
}

/** Writes HH:MM the way this browser writes times. */
const localTime = (time: string) => new Date(`2000-01-01T${time}`).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });

export function describeCron(cron: string): string {
  const t = parseTiming(cron);
  switch (t.repeat) {
    case 'once': return 'Once';
    case 'hourly': return `Every hour at :${t.time.slice(3)}`;
    case 'daily': return `Every day at ${localTime(t.time)}`;
    case 'weekdays': return `Weekdays at ${localTime(t.time)}`;
    case 'weekly': return `Every ${DAYS[t.weekday]} at ${localTime(t.time)}`;
    case 'monthly': return `Day ${t.monthday} of every month at ${localTime(t.time)}`;
    case 'custom': return `Repeats on ${cron}`;
  }
}
