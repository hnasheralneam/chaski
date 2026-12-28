import { useSyncExternalStore } from 'react';
import type { Attachment } from '../types';

/** A message that is written but not sent. */
export interface MessageDraft {
  text: string;
  files: Attachment[];
}

/** The draft of the start page, which has no session yet. */
export const NEW_SESSION = 'new';

const EMPTY: MessageDraft = { text: '', files: [] };
const PREFIX = 'chaski-draft:';
/** How long after the last change a draft is written to storage. */
const SAVE_MS = 300;

/** Holds this page's drafts, also where the browser refuses storage. */
const drafts = new Map<string, MessageDraft>();
const listeners = new Set<() => void>();

function load(id: string): MessageDraft {
  try {
    const saved = JSON.parse(localStorage.getItem(PREFIX + id) ?? 'null');
    if (typeof saved?.text === 'string' && Array.isArray(saved.files)) return { text: saved.text, files: saved.files };
  } catch { /* unreadable or blocked: start empty */ }
  return EMPTY;
}

export function readDraft(id: string): MessageDraft {
  const draft = drafts.get(id) ?? load(id);
  drafts.set(id, draft);
  return draft;
}

// Storage writes are synchronous disk work, so they happen after the typing stops, and at once when the page goes
// away. The map above stays the current draft meanwhile.
const pending = new Set<string>();
let timer: ReturnType<typeof setTimeout> | undefined;

function save(id: string) {
  const draft = drafts.get(id) ?? EMPTY;
  try {
    if (draft.text || draft.files.length) localStorage.setItem(PREFIX + id, JSON.stringify(draft));
    else localStorage.removeItem(PREFIX + id);
  } catch { /* the draft lasts until the page closes */ }
}

function flush() {
  clearTimeout(timer);
  timer = undefined;
  for (const id of pending) save(id);
  pending.clear();
}

if (typeof window !== 'undefined' && typeof document !== 'undefined') {
  window.addEventListener('pagehide', flush);
  document.addEventListener('visibilitychange', () => { if (document.visibilityState === 'hidden') flush(); });
}

export function writeDraft(id: string, draft: MessageDraft) {
  drafts.set(id, draft);
  for (const l of listeners) l();
  pending.add(id);
  timer ??= setTimeout(flush, SAVE_MS);
}

export const clearDraft = (id: string) => writeDraft(id, EMPTY);

/** Adds a suggested prompt after anything already typed, for the user to review and send. */
export function appendDraft(id: string, prompt: string) {
  const draft = readDraft(id);
  writeDraft(id, { ...draft, text: draft.text.trim() ? `${draft.text}\n${prompt}` : prompt });
}

/** The draft of a session, kept current wherever it is changed. */
export function useDraft(id: string): MessageDraft {
  return useSyncExternalStore((onChange) => { listeners.add(onChange); return () => { listeners.delete(onChange); }; }, () => readDraft(id));
}

/** Puts a message that could not be sent back in front of what was typed since. */
export function restoreDraft(id: string, { text, files }: MessageDraft) {
  const now = readDraft(id);
  writeDraft(id, { text: [text, now.text].filter(Boolean).join('\n'), files: [...files, ...now.files] });
}
