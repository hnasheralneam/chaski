import type { Session } from '../types';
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
    if (s.updated_at > p.last) p.last = s.updated_at;
    projects.set(s.workspace_path, p);
  }
  return [...projects.values()].sort((a, b) => b.last.localeCompare(a.last)).slice(0, limit);
}
