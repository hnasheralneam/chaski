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

const byRecent = (a: Session, b: Session) => b.updated_at.localeCompare(a.updated_at);

export function useSessions(ready: boolean, activeId: string | null, showArchived: boolean, onError: (e: unknown) => void) {
  const [sessions, setSessions] = useState<Session[]>([]);
  const [loaded, setLoaded] = useState(false);
  const [detail, setDetail] = useState<SessionDetail | null>(null);
  const [streamingText, setStreamingText] = useState('');
  const [liveOutput, setLiveOutput] = useState<Record<string, string>>({});
  const [connected, setConnected] = useState(true);

  const activeRef = useRef(activeId);
  activeRef.current = activeId;
  const archivedRef = useRef(showArchived);
  archivedRef.current = showArchived;
  const streamRef = useRef('');
  const commitRef = useRef(0);

  const setStream = (text: string) => {
    streamRef.current = text;
    setStreamingText(text);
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
      const next = await api.getSession(id);
      if (activeRef.current !== id) return;
      next.events = next.events || [];
      // Events are immutable, so keep existing objects and let memoized rows skip rendering.
      setDetail((prev) => {
        if (prev?.session.id !== id) return next;
        const lastSeq = prev.events[prev.events.length - 1]?.seq ?? 0;
        return { ...next, events: [...prev.events, ...next.events.filter((e) => e.seq > lastSeq)] };
      });
      // Drop only the streamed prefix that is now persisted; newer deltas belong to the next step.
      if (committed > 0) {
        setStream(streamRef.current.slice(committed));
        commitRef.current = Math.max(0, commitRef.current - committed);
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
    setStream('');
    commitRef.current = 0;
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
          if (active) setStream(streamRef.current + (ev.delta || ''));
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
            queueDetail();
          }
          return;
        }
        case 'pg_event': {
          const now = new Date().toISOString();
          setSessions((list) =>
            list.map((s) => (s.id === ev.session_id ? { ...s, updated_at: now } : s)).sort(byRecent));
          if (active) {
            if (ev.data?.kind === 'assistant/message' || ev.data?.kind === 'run/interrupted') {
              commitRef.current = streamRef.current.length;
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
        setStream('');
        commitRef.current = 0;
        queueList();
        queueDetail();
      }
    });
  }, [ready, refreshDetail, refreshSessions]);

  return { sessions, loaded, detail, streamingText, liveOutput, connected, refreshSessions, refreshDetail };
}
