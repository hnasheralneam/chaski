import { useCallback, useEffect, useRef, useState } from 'react';
import type { Attachment, QueuedMessage, SessionDetail, SessionEvent } from '../types';

/** A message on its way: shown at once, until the server's own copy takes its place. */
export interface Pending {
  /** Null until the session it starts exists. */
  sessionId: string | null;
  text: string;
  /** The newest event when it was sent; its own copy is newer. */
  after: number;
  /** It waits behind a running turn, so its copy shows up in the queue. */
  queued: boolean;
  /** The message as it will look in the conversation. */
  event: SessionEvent;
}

/** How long a message the server took may stay without its copy appearing, for instance because it was already deleted. */
const GRACE_MS = 5000;

const same = (p: Pending, text: string) => text.trim() === p.text;

export function usePending(sessionId: string | null, detail: SessionDetail | null) {
  const [pending, setPending] = useState<Pending | null>(null);
  const graceTimersRef = useRef<Set<number>>(new Set());

  useEffect(() => () => {
    for (const id of graceTimersRef.current) window.clearTimeout(id);
    graceTimersRef.current.clear();
  }, []);

  const begin = useCallback((text: string, attachments: Attachment[], after: number, queued: boolean) => {
    const event: SessionEvent = { id: -1, session_id: sessionId ?? '', seq: after + 1, kind: 'user/message', source: 'web', payload: { content: text, attachments }, created_at: new Date().toISOString() };
    const p: Pending = { sessionId, text, after, queued, event };
    setPending(p);
    const mine = (now: Pending | null) => now?.event === event;
    return {
      /** The session now exists. */
      in: (id: string) => setPending((now) => (mine(now) ? { ...p, sessionId: id } : now)),
      /** The server took the message. */
      taken: () => {
        const timer = window.setTimeout(() => {
          graceTimersRef.current.delete(timer);
          setPending((now) => (mine(now) ? null : now));
        }, GRACE_MS);
        graceTimersRef.current.add(timer);
      },
      failed: () => setPending((now) => (mine(now) ? null : now)),
    };
  }, [sessionId]);

  const here = pending && pending.sessionId === sessionId ? pending : null;
  const loaded = detail?.session.id === sessionId ? detail : null;
  const inChat = here && loaded?.events.some((e) => e.seq > here.after && e.kind === 'user/message' && same(here, e.payload.content ?? ''));
  const inQueue = here?.queued && loaded?.queue?.some((q) => same(here, q.text));
  const arrived = Boolean(inChat || inQueue);
  useEffect(() => { if (arrived) setPending(null); }, [arrived]);

  const shown = arrived ? null : here;
  /** The queue without the message that is already shown in the conversation. */
  const visible = (queue: QueuedMessage[]) => (shown && !shown.queued ? queue.filter((q) => !same(shown, q.text)) : queue);
  return { pending: shown, begin, visible };
}
