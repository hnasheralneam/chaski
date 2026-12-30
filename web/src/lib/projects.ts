import type { PendingApproval, Session } from '../types';
import { dayGroup } from './format.ts';

export type Grouping = 'day' | 'project';

export interface SessionGroup {
  key: string;
  label: string;
  /** The full path of a project. */
  hint?: string;
  items: Session[];
}

export const folderName = (path: string) => path.split('/').filter(Boolean).pop() ?? path;

/** An instant as a number. Times arrive with different precisions, from the server and from this browser, so they are
 *  compared as numbers and never as text. */
export const instant = (iso: string) => Date.parse(iso);

/** Tells which sessions wait for the user. A subagent's request leaves its main session running, so the status alone does not tell. */
export function waitingOnUser(approvals: PendingApproval[]): (s: Session) => boolean {
  const asking = new Set(approvals.map((a) => a.root_id));
  return (s) => s.status === 'waiting' || asking.has(s.id);
}

/** A session is at work during its own turn, and while subagents it started in the background are not done. */
export const isWorking = (s: Session) => s.status !== 'idle' || Boolean(s.subagents_working);

/** A session's last finished turn ended in failure. */
export const isFailed = (s: Session) => !isWorking(s) && s.last_outcome === 'failed';

/** A session is unread when it has events after the moment it was last opened. */
export function isUnread(s: Session): boolean {
  if (s.last_seq === 0) return false;
  return !s.seen_at || instant(s.updated_at) > instant(s.seen_at);
}

/** Splits sessions, newest first, into pinned ones and then days or projects. */
export function groupSessions(sessions: Session[], by: Grouping, now = new Date()): SessionGroup[] {
  const groups = new Map<string, SessionGroup>();
  const pinned: SessionGroup = { key: 'pinned', label: 'Pinned', items: [] };
  for (const s of sessions) {
    if (s.pinned_at) {
      pinned.items.push(s);
      continue;
    }
    const label = by === 'day' ? dayGroup(s.updated_at, now) : folderName(s.workspace_path);
    const key = by === 'day' ? label : s.workspace_path;
    const group = groups.get(key) ?? { key, label, hint: by === 'project' ? s.workspace_path : undefined, items: [] };
    group.items.push(s);
    groups.set(key, group);
  }
  return [...(pinned.items.length ? [pinned] : []), ...groups.values()];
}

export interface Project { path: string; name: string; sessions: number; last: string }

/** The folders that recent sessions worked in, most recent first. */
export function recentProjects(sessions: Session[], limit = 6): Project[] {
  const projects = new Map<string, Project>();
  for (const s of sessions) {
    const p = projects.get(s.workspace_path) ?? { path: s.workspace_path, name: folderName(s.workspace_path), sessions: 0, last: s.updated_at };
    p.sessions++;
    if (instant(s.updated_at) > instant(p.last)) p.last = s.updated_at;
    projects.set(s.workspace_path, p);
  }
  return [...projects.values()].sort((a, b) => instant(b.last) - instant(a.last)).slice(0, limit);
}
