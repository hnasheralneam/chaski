import { useCallback, useEffect, useRef, useState } from 'react';
import { api, connectWS, UnauthorizedError } from '../api';
import type { Session, SessionDetail, StreamEvent } from '../types';

/** Runs fn at most once at a time; calls made meanwhile collapse into one trailing run. */
function coalesce(fn: () => Promise<void>, delayMs: number): () => void {
  let timer: number | undefined;
  let running = false;
  let again = false;
  const run = async () => {
    timer = undefined;
    running = true;
    await fn();
    running = false;
    if (again) {
      again = false;
      schedule();
    }
  };
  const schedule = () => {
    if (running) again = true;
    else if (timer === undefined) timer = window.setTimeout(run, delayMs);
  };
  return schedule;
}

/** Model output that is not saved yet. */
export interface Streaming {
  text: string;
  thinking: string;
  /** Why the last attempt failed, while the server tries again. */
  retry?: string;
}

const NOTHING: Streaming = { text: '', thinking: '' };

const byRecent = (a: Session, b: Session) => b.updated_at.localeCompare(a.updated_at);

/** A session is unread when it has events after the moment it was last opened. */
export function isUnread(s: Session): boolean {
  if (s.last_seq === 0) return false;
  return !s.seen_at || s.updated_at > s.seen_at;
}

export function useSessions(ready: boolean, activeId: string | null, showArchived: boolean, onError: (e: unknown) => void) {
  const [sessions, setSessions] = useState<Session[]>([]);
  const [loaded, setLoaded] = useState(false);
  const [detail, setDetail] = useState<SessionDetail | null>(null);
  const [streaming, setStreaming] = useState<Streaming>(NOTHING);
  const [schedulesVersion, setSchedulesVersion] = useState(0);
  const [liveOutput, setLiveOutput] = useState<Record<string, string>>({});
  const [connected, setConnected] = useState(true);

  const activeRef = useRef(activeId);
  activeRef.current = activeId;
  const archivedRef = useRef(showArchived);
  archivedRef.current = showArchived;
  const streamRef = useRef(NOTHING);
  const commitRef = useRef<Streaming | null>(null);
  const detailRef = useRef<SessionDetail | null>(null);
  detailRef.current = detail;

  const setStream = (next: Streaming) => {
    streamRef.current = next;
    setStreaming(next);
  };

  const refreshSessions = useCallback(async () => {
    try {
      const r = await api.listSessions(archivedRef.current);
      setSessions((r.sessions || []).sort(byRecent));
      setLoaded(true);
    } catch (e) {
      onError(e);
    }
  }, [onError]);

  const refreshDetail = useCallback(async () => {
    const id = activeRef.current;
    if (!id) return;
    const committed = commitRef.current;
    try {
      const have = detailRef.current?.session.id === id ? detailRef.current : null;
      const next = await api.getSession(id, have?.events[have.events.length - 1]?.seq, have?.session.request_header?.header_hash);
      if (activeRef.current !== id) return;
      next.events = next.events || [];
      // Events are immutable, so keep existing objects and let memoized rows skip rendering.
      setDetail((prev) => {
        if (prev?.session.id !== id) return next;
        const lastSeq = prev.events[prev.events.length - 1]?.seq ?? 0;
        const session = { ...next.session, request_header: next.session.request_header ?? prev.session.request_header };
        return { ...next, session, events: [...prev.events, ...next.events.filter((e) => e.seq > lastSeq)] };
      });
      // Opening the session marks it read in the list right away.
      if (next.session.seen_at) {
        const seenAt = next.session.seen_at;
        setSessions((list) => list.map((s) => (s.id === id ? { ...s, seen_at: seenAt } : s)));
      }
      // Drop only the streamed prefix that is now persisted; newer deltas belong to the next step.
      if (committed) {
        const now = streamRef.current;
        setStream({ retry: now.retry, text: now.text.slice(committed.text.length), thinking: now.thinking.slice(committed.thinking.length) });
        const later = commitRef.current;
        commitRef.current = later === committed || !later ? null : { text: later.text.slice(committed.text.length), thinking: later.thinking.slice(committed.thinking.length) };
      }
    } catch (e) {
      if (activeRef.current !== id) return;
      if (!(e instanceof UnauthorizedError)) setDetail(null);
      onError(e);
    }
  }, [onError]);

  useEffect(() => {
    if (ready) refreshSessions();
  }, [ready, showArchived, refreshSessions]);

  useEffect(() => {
    setStream(NOTHING);
    commitRef.current = null;
    setLiveOutput({});
    setDetail(null);
    if (ready && activeId) refreshDetail();
  }, [ready, activeId, refreshDetail]);

  useEffect(() => {
    if (!ready) return;
    const queueList = coalesce(refreshSessions, 250);
    const queueDetail = coalesce(refreshDetail, 80);

    const onEvent = (ev: StreamEvent) => {
      const active = ev.session_id === activeRef.current;
      switch (ev.type) {
        case 'assistant_delta':
          if (active) setStream({ ...streamRef.current, retry: undefined, text: streamRef.current.text + (ev.delta || '') });
          return;
        case 'reasoning_delta':
          if (active) setStream({ ...streamRef.current, retry: undefined, thinking: streamRef.current.thinking + (ev.delta || '') });
          return;
        case 'stream_retry':
          // The failed attempt's output is void; only what is already being saved stays.
          if (active) setStream({ ...(commitRef.current ?? NOTHING), retry: String(ev.data || '') });
          return;
        case 'approval':
        case 'children_updated':
        case 'jobs_updated':
          if (active) queueDetail();
          return;
        case 'schedules_updated':
          setSchedulesVersion((v) => v + 1);
          return;
        case 'tool_output': {
          const callId = ev.tool_call_id;
          if (active && callId) setLiveOutput((p) => ({ ...p, [callId]: ((p[callId] || '') + (ev.delta || '')).slice(-20_000) }));
          return;
        }
        case 'queue_updated':
          if (active) setDetail((d) => (d ? { ...d, queue: ev.queue || [] } : d));
          return;
        case 'session_status': {
          const status = ev.status as Session['status'];
          setSessions((list) => list.map((s) => (s.id === ev.session_id ? { ...s, status } : s)));
          if (active) {
            setDetail((d) => (d ? { ...d, session: { ...d.session, status } } : d));
            if (status === 'idle' && streamRef.current.retry) setStream({ ...streamRef.current, retry: undefined });
            queueDetail();
          }
          return;
        }
        case 'pg_event': {
          const now = new Date().toISOString();
          // A persisted event makes the session unread again unless it is the one open.
          setSessions((list) =>
            list.map((s) => (s.id === ev.session_id && !active
              ? { ...s, updated_at: now, seen_at: undefined }
              : s)).sort(byRecent));
          if (active) {
            if (ev.data?.kind === 'assistant/message' || ev.data?.kind === 'run/interrupted') {
              commitRef.current = streamRef.current;
            }
            queueDetail();
          }
          return;
        }
        case 'pg_session_status':
          if (active) queueDetail();
          return;
        case 'pg_session_created':
        case 'pg_session_updated':
        case 'pg_session_deleted':
          queueList();
          if (active && ev.type === 'pg_session_updated') queueDetail();
      }
    };

    return connectWS(onEvent, (up, isReconnect) => {
      setConnected(up);
      if (up && isReconnect) {
        setStream(NOTHING);
        commitRef.current = null;
        queueList();
        queueDetail();
      }
    });
  }, [ready, refreshDetail, refreshSessions]);

  return { sessions, loaded, detail, streaming, schedulesVersion, liveOutput, connected, refreshSessions, refreshDetail };
}
