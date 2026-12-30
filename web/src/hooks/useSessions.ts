import { useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react';
import { LruCache } from '../lib/cache';
import { Feed } from '../lib/feed';
import { instant } from '../lib/projects';
import { ApiError, api, connectWS, UnauthorizedError } from '../api';
import type { PeerErrorEvent, PeerMessage, PeerMessageEvent, PeerTypingEvent, PendingApproval, Session, SessionDetail, StreamEvent } from '../types';

/** Runs fn at most once at a time; calls made meanwhile collapse into one trailing run. cancel drops a pending one. */
function coalesce(fn: () => Promise<void>, delayMs: number): { schedule: () => void; cancel: () => void } {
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
  const cancel = () => {
    clearTimeout(timer);
    timer = undefined;
    again = false;
  };
  return { schedule, cancel };
}

/** Model output that is not saved yet. */
export interface Streaming {
  text: string;
  thinking: string;
  /** Why the last attempt failed, while the server tries again. */
  retry?: string;
  /** The tool call being written, and how much of it there is. */
  writing?: { tool: string; bytes: number };
}

/** What arrives while the model or a tool works, before it is saved. */
export interface Live {
  streaming: Streaming;
  /** Output of running tools, by call ID. */
  output: Record<string, string>;
}

const NOTHING: Streaming = { text: '', thinking: '' };

/** Why the open session is not on screen. */
export interface LoadFailure {
  /** There is no such session, so trying again is pointless. */
  missing: boolean;
  message: string;
}

const RETRY_MS = 3000;

/** Streamed output is drawn at this pace, which looks fluent and leaves the page free. */
const DRAW_MS = 80;

/** Compares lists by content: a job that ended or a child that changed leaves the length as it was. */
const sameList = (a: unknown[] | null | undefined, b: unknown[] | null | undefined) =>
  a === b || ((a?.length ?? 0) === (b?.length ?? 0) && JSON.stringify(a ?? []) === JSON.stringify(b ?? []));
const byRecent = (a: Session, b: Session) => instant(b.updated_at) - instant(a.updated_at);

export function useSessions(
  ready: boolean,
  activeId: string | null,
  showArchived: boolean,
  onError: (e: unknown) => void,
  initial?: { sessions: Session[]; approvals: PendingApproval[] } | null,
  focusSeq?: number,
) {
  const [sessions, setSessions] = useState<Session[]>([]);
  const [approvals, setApprovals] = useState<PendingApproval[]>([]);
  const [loaded, setLoaded] = useState(false);
  const [detail, setDetail] = useState<SessionDetail | null>(null);
  const [loadingOlder, setLoadingOlder] = useState(false);
  const [loadError, setLoadError] = useState<LoadFailure | null>(null);
  const [live] = useState(() => new Feed<Live>({ streaming: NOTHING, output: {} }));
  const [schedulesVersion, setSchedulesVersion] = useState(0);
  const [sitesVersion, setSitesVersion] = useState(0);
  const [settingsVersion, setSettingsVersion] = useState(0);
  const [pluginsVersion, setPluginsVersion] = useState(0);
  const [noticesVersion, setNoticesVersion] = useState(0);
  const [peersVersion, setPeersVersion] = useState(0);
  const [peerStatusVersion, setPeerStatusVersion] = useState(0);
  const [lastPeerMessage, setLastPeerMessage] = useState<PeerMessageEvent | null>(null);
  const [lastPeerError, setLastPeerError] = useState<PeerErrorEvent | null>(null);
  const [peerTyping, setPeerTyping] = useState<Record<string, (PeerTypingEvent & { at: number })[]>>({});
  const typingPruneTimers = useRef<Map<string, number>>(new Map());
  const sessionsRequestRef = useRef(0);
  const detailRequestRef = useRef(0);
  const loadOlderRequestRef = useRef(0);
  const lastPeerEventAtRef = useRef(0);
  const deletingIdsRef = useRef<Set<string>>(new Set());
  const [connected, setConnected] = useState(true);

  const nextPeerEventAt = useCallback(() => {
    const next = Math.max(Date.now(), lastPeerEventAtRef.current + 1);
    lastPeerEventAtRef.current = next;
    return next;
  }, []);

  const activeRef = useRef(activeId);
  activeRef.current = activeId;
  const focusSeqRef = useRef(focusSeq);
  focusSeqRef.current = focusSeq;
  const archivedRef = useRef(showArchived);
  archivedRef.current = showArchived;
  const loadingOlderRef = useRef(false);
  const streamRef = useRef(NOTHING);
  const commitRef = useRef<Streaming | null>(null);
  const detailRef = useRef<SessionDetail | null>(null);
  detailRef.current = detail;
  const detailCacheRef = useRef(new LruCache<string, SessionDetail>(20));

  const retryRef = useRef<number | undefined>(undefined);
  const attemptedFocusRef = useRef<{ id: string; seq: number } | null>(null);
  // What the next delta fetch should ask the server to check, because the events that answer it arrived since.
  const checkRef = useRef(false);
  // Counts the reasons to read the subagents again, and how many of them an applied response has answered.
  const childrenRef = useRef({ wanted: 0, answered: 0 });

  const drawRef = useRef<number | undefined>(undefined);
  const outputRef = useRef<Record<string, string>>({});

  const draw = () => {
    clearTimeout(drawRef.current);
    drawRef.current = undefined;
    live.set({ streaming: streamRef.current, output: outputRef.current });
  };

  const setStream = (next: Streaming) => {
    streamRef.current = next;
    draw();
  };

  const drawSoon = () => {
    drawRef.current ??= window.setTimeout(draw, DRAW_MS);
  };

  const refreshSessions = useCallback(async () => {
    const req = ++sessionsRequestRef.current;
    try {
      const r = await api.listSessions(archivedRef.current);
      if (req !== sessionsRequestRef.current) return;
      const deleting = deletingIdsRef.current;
      const list = deleting.size > 0
        ? (r.sessions || []).filter((s) => !deleting.has(s.id))
        : (r.sessions || []);
      const nextApprovals = deleting.size > 0
        ? (r.approvals ?? []).filter((a) => !deleting.has(a.session_id))
        : (r.approvals ?? []);
      setSessions(list.sort(byRecent));
      setApprovals(nextApprovals);
      setLoaded(true);
    } catch (e) {
      if (req !== sessionsRequestRef.current) return;
      onError(e);
    }
  }, [onError]);

  const removeFromState = useCallback((id: string) => {
    detailCacheRef.current.delete(id);
    setSessions((list) => {
      const next = list.filter((s) => s.id !== id);
      return next.length === list.length ? list : next;
    });
    setApprovals((list) => {
      const next = list.filter((a) => a.session_id !== id);
      return next.length === list.length ? list : next;
    });
    setDetail((d) => (d?.session.id === id ? null : d));
  }, []);

  const deleteSession = useCallback(async (id: string) => {
    deletingIdsRef.current.add(id);
    removeFromState(id);
    try {
      await api.deleteSession(id);
    } catch (e) {
      deletingIdsRef.current.delete(id);
      await refreshSessions();
      throw e;
    } finally {
      deletingIdsRef.current.delete(id);
    }
  }, [refreshSessions, removeFromState]);

  const refreshDetail = useCallback(async () => {
    clearTimeout(retryRef.current);
    const id = activeRef.current;
    if (!id) return;
    const req = ++detailRequestRef.current;
    const committed = commitRef.current;
    const wantCheck = checkRef.current;
    const childrenWanted = childrenRef.current.wanted;
    const wantChildren = childrenWanted > childrenRef.current.answered;
    checkRef.current = false;
    try {
      const fSeq = focusSeqRef.current ?? 0;
      const have = detailRef.current?.session.id === id ? detailRef.current : null;
      const focusTried = attemptedFocusRef.current?.id === id && attemptedFocusRef.current?.seq === fSeq;
      const missingFocus = fSeq > 0 && !focusTried && (!have || !have.events.some((e) => e.seq === fSeq));
      const next = have && !missingFocus
        ? await api.getSession(id, have.events[have.events.length - 1]?.seq, have.session.request_header?.header_hash, 0, 0, { check: wantCheck, children: wantChildren })
        : await api.getSession(id, 0, '', 150, fSeq);
      if (activeRef.current !== id || req !== detailRequestRef.current) return;
      if (fSeq > 0 && (!have || missingFocus)) {
        attemptedFocusRef.current = { id, seq: fSeq };
      }
      childrenRef.current.answered = Math.max(childrenRef.current.answered, childrenWanted);
      setLoadError(null);
      next.events = next.events || [];
      // Events are immutable, so keep existing objects and let memoized rows skip rendering.
      setDetail((prev) => {
        const merged = prev?.session.id !== id || missingFocus
          ? next
          : (() => {
              const lastSeq = prev.events[prev.events.length - 1]?.seq ?? 0;
              const newEvents = next.events.filter((e) => e.seq > lastSeq);
              const nextHeaderOutdated = next.header_outdated ?? prev.header_outdated;
              const sameSession =
                prev.session.status === next.session.status &&
                prev.session.updated_at === next.session.updated_at &&
                prev.session.seen_at === next.session.seen_at &&
                prev.session.title === next.session.title &&
                prev.session.last_seq === next.session.last_seq &&
                prev.session.model_alias === next.session.model_alias &&
                prev.session.effort === next.session.effort &&
                prev.session.approval === next.session.approval &&
                prev.session.last_outcome === next.session.last_outcome &&
                JSON.stringify(prev.session.goal ?? null) === JSON.stringify(next.session.goal ?? null);
              if (
                newEvents.length === 0 &&
                sameSession &&
                nextHeaderOutdated === prev.header_outdated &&
                sameList(prev.approvals, next.approvals) &&
                sameList(prev.queue, next.queue) &&
                (!next.children || sameList(prev.children, next.children)) &&
                sameList(prev.jobs, next.jobs)
              ) {
                return prev;
              }
              const session = { ...next.session, request_header: next.session.request_header ?? prev.session.request_header };
              return {
                ...next,
                session,
                has_more: prev.has_more,
                header_outdated: nextHeaderOutdated,
                children: next.children ?? prev.children,
                events: newEvents.length === 0 ? prev.events : [...prev.events, ...newEvents],
              };
            })();
        detailCacheRef.current.set(id, merged);
        return merged;
      });
      // Opening the session marks it read in the list right away.
      if (next.session.seen_at) {
        const seenAt = next.session.seen_at;
        setSessions((list) => {
          const i = list.findIndex((s) => s.id === id);
          if (i < 0 || list[i].seen_at === seenAt) return list;
          const copy = list.slice();
          copy[i] = { ...copy[i], seen_at: seenAt };
          return copy;
        });
      }
      // Drop only the streamed prefix that is now persisted; newer deltas belong to the next step.
      if (committed) {
        const now = streamRef.current;
        setStream({ retry: now.retry, writing: now.writing === committed.writing ? undefined : now.writing, text: now.text.slice(committed.text.length), thinking: now.thinking.slice(committed.thinking.length) });
        const later = commitRef.current;
        commitRef.current = later === committed || !later ? null : { text: later.text.slice(committed.text.length), thinking: later.thinking.slice(committed.thinking.length) };
      }
    } catch (e) {
      if (activeRef.current !== id || req !== detailRequestRef.current) return;
      checkRef.current = checkRef.current || wantCheck;
      if (e instanceof UnauthorizedError) {
        onError(e);
        return;
      }
      const missing = e instanceof ApiError && (e.status === 404 || e.status === 400);
      if (missing) {
        detailCacheRef.current.delete(id);
        setDetail(null);
      }
      // A loaded conversation stays readable through a passing failure.
      setLoadError({ missing, message: e instanceof ApiError ? e.message : 'Chaski cannot be reached' });
      if (!missing) {
        clearTimeout(retryRef.current);
        retryRef.current = window.setTimeout(refreshDetail, RETRY_MS);
      }
    }
  }, [onError]);

  const hydratedRef = useRef(false);
  useEffect(() => {
    if (!initial || hydratedRef.current) return;
    hydratedRef.current = true;
    setSessions([...initial.sessions].sort(byRecent));
    setApprovals(initial.approvals);
    setLoaded(true);
  }, [initial]);

  const initialArchivedRef = useRef(showArchived);
  useEffect(() => {
    if (!ready) return;
    if (hydratedRef.current && showArchived === initialArchivedRef.current) {
      hydratedRef.current = false;
      return;
    }
    refreshSessions();
  }, [ready, showArchived, refreshSessions]);

  const loadOlder = useCallback(async () => {
    const cur = detailRef.current;
    const id = activeRef.current;
    const firstSeq = cur?.events[0]?.seq;
    if (!id || !cur || cur.session.id !== id || !cur.has_more || !firstSeq || loadingOlderRef.current) return;
    const req = ++loadOlderRequestRef.current;
    loadingOlderRef.current = true;
    setLoadingOlder(true);
    try {
      const older = await api.getOlderEvents(id, firstSeq, 150);
      if (activeRef.current !== id || req !== loadOlderRequestRef.current) return;
      const incoming = older.events || [];
      setDetail((prev) => {
        if (prev?.session.id !== id) return prev;
        const head = prev.events[0]?.seq ?? Infinity;
        const merged = { ...prev, has_more: older.has_more, events: [...incoming.filter((e) => e.seq < head), ...prev.events] };
        detailCacheRef.current.set(id, merged);
        return merged;
      });
    } catch (e) {
      if (activeRef.current !== id || req !== loadOlderRequestRef.current) return;
      onError(e);
    } finally {
      if (activeRef.current === id && req === loadOlderRequestRef.current) {
        loadingOlderRef.current = false;
        setLoadingOlder(false);
      }
    }
  }, [onError]);

  /** Loads a session that is likely to be opened next, so that it shows at once. */
  const preload = useCallback(async (id: string) => {
    if (id === activeRef.current || detailCacheRef.current.get(id)) return;
    try {
      const next = await api.getSession(id, 0, '', 150);
      if (id === activeRef.current || detailCacheRef.current.get(id)) return;
      detailCacheRef.current.set(id, { ...next, events: next.events || [] });
    } catch {
      // Opening it loads it again and reports what is wrong.
    }
  }, []);

  // Before the paint, so that a session loaded earlier replaces the last one without an empty frame between them.
  useLayoutEffect(() => {
    attemptedFocusRef.current = null;
    outputRef.current = {};
    setStream(NOTHING);
    commitRef.current = null;
    loadOlderRequestRef.current++;
    loadingOlderRef.current = false;
    setLoadingOlder(false);
    setLoadError(null);
    if (!ready) {
      detailCacheRef.current.clear();
      detailRef.current = null;
      setDetail(null);
    } else if (activeId) {
      const cached = detailCacheRef.current.get(activeId) ?? null;
      const fSeq = focusSeqRef.current ?? 0;
      const usable = cached && (!fSeq || cached.events.some((e) => e.seq === fSeq)) ? cached : null;
      detailRef.current = usable;
      setDetail(usable);
      // Its subagents may have moved on while another session was open.
      childrenRef.current.wanted++;
      refreshDetail();
    } else {
      detailRef.current = null;
      setDetail(null);
    }
    return () => {
      clearTimeout(retryRef.current);
      clearTimeout(drawRef.current);
      drawRef.current = undefined;
    };
  }, [ready, activeId, focusSeq, refreshDetail]);

  useEffect(() => {
    if (!ready) return;
    const queueList = coalesce(refreshSessions, 250);
    const queueDetail = coalesce(refreshDetail, 80);

    const isChild = (id?: string) => Boolean(detailRef.current?.children?.some((c) => c.id === id));

    const onEvent = (ev: StreamEvent) => {
      const active = ev.session_id === activeRef.current;
      switch (ev.type) {
        case 'assistant_delta': {
          if (!active) return;
          const first = streamRef.current.text === '';
          streamRef.current = { ...streamRef.current, retry: undefined, text: streamRef.current.text + (ev.delta || '') };
          if (first) draw();
          else drawSoon();
          return;
        }
        case 'reasoning_delta': {
          if (!active) return;
          const first = streamRef.current.thinking === '';
          streamRef.current = { ...streamRef.current, retry: undefined, thinking: streamRef.current.thinking + (ev.delta || '') };
          if (first) draw();
          else drawSoon();
          return;
        }
        case 'tool_delta': {
          if (!active) return;
          const first = !streamRef.current.writing;
          streamRef.current = { ...streamRef.current, retry: undefined, writing: { tool: ev.tool_name ?? '', bytes: Number(ev.data) || 0 } };
          if (first) draw();
          else drawSoon();
          return;
        }
        case 'stream_retry':
          // The failed attempt's output is void; only what is already being saved stays.
          if (active) setStream({ ...(commitRef.current ?? NOTHING), retry: String(ev.data || '') });
          return;
        case 'approval':
        case 'credential':
          queueList.schedule();
          if (active) queueDetail.schedule();
          return;
        case 'children_updated':
          queueList.schedule(); // it tells which sessions have subagents at work
          if (active) {
            childrenRef.current.wanted++;
            queueDetail.schedule();
          }
          return;
        case 'jobs_updated':
          if (active) queueDetail.schedule();
          return;
        case 'schedules_updated':
          setSchedulesVersion((v) => v + 1);
          return;
        case 'sites_updated':
          setSitesVersion((v) => v + 1);
          return;
        case 'settings_updated':
          checkRef.current = true;
          setSettingsVersion((v) => v + 1);
          return;
        case 'plugins_updated':
          checkRef.current = true;
          setPluginsVersion((v) => v + 1);
          return;
        case 'peer_typing': {
          const d = ev.data as PeerTypingEvent | undefined;
          if (d?.channel_id && d.member_id) {
            const key = `${d.channel_id}:${d.member_id}`;
            const prevTimer = typingPruneTimers.current.get(key);
            if (prevTimer) window.clearTimeout(prevTimer);
            setPeerTyping((prev) => {
              const cur = (prev[d.channel_id] || []).filter((t) => t.member_id !== d.member_id && Date.now() - t.at < 8000);
              return { ...prev, [d.channel_id]: d.active ? [...cur, { ...d, at: Date.now() }] : cur };
            });
            if (d.active) {
              const timer = window.setTimeout(() => {
                typingPruneTimers.current.delete(key);
                setPeerTyping((prev) => {
                  const list = prev[d.channel_id];
                  if (!list) return prev;
                  const next = list.filter((t) => Date.now() - t.at < 8000);
                  return next.length === list.length ? prev : { ...prev, [d.channel_id]: next };
                });
              }, 8200);
              typingPruneTimers.current.set(key, timer);
            } else {
              typingPruneTimers.current.delete(key);
            }
          }
          return;
        }
        case 'peer_message': {
          const d = ev.data as { server_id?: string; channel_id?: string; message?: PeerMessage } | undefined;
          if (d?.server_id && d?.channel_id && d?.message) {
            setLastPeerMessage({ server_id: d.server_id, channel_id: d.channel_id, message: d.message, at: nextPeerEventAt() });
          }
          setPeersVersion((v) => v + 1);
          return;
        }
        case 'peer_error': {
          const d = ev.data as { server_id?: string; code?: string; error?: string } | undefined;
          if (d?.error) {
            setLastPeerError({ server_id: d.server_id || '', code: d.code || '', error: d.error, at: nextPeerEventAt() });
          }
          return;
        }
        case 'peer_status':
        case 'peer_request':
        case 'peer_grants':
          setPeerStatusVersion((v) => v + 1);
          setPeersVersion((v) => v + 1);
          return;
        case 'tool_output': {
          const callId = ev.tool_call_id;
          if (!active || !callId) return;
          outputRef.current = { ...outputRef.current, [callId]: ((outputRef.current[callId] || '') + (ev.delta || '')).slice(-20_000) };
          drawSoon();
          return;
        }
        case 'queue_updated':
          if (active) setDetail((d) => (d ? { ...d, queue: ev.queue || [] } : d));
          return;
        case 'session_status': {
          const status = ev.status as Session['status'];
          const last_outcome = ev.outcome as Session['last_outcome'];
          const patch = last_outcome ? { status, last_outcome } : { status };
          setSessions((list) => list.map((s) => (s.id === ev.session_id ? { ...s, ...patch } : s)));
          if (active) {
            setDetail((d) => (d ? { ...d, session: { ...d.session, ...patch } } : d));
            if (status === 'idle' && streamRef.current.retry) setStream({ ...streamRef.current, retry: undefined });
            queueDetail.schedule();
          }
          return;
        }
        case 'pg_event': {
          // A subagent of the open session started, or took another turn.
          if (active ? ev.data?.kind === 'subagent/event' : ev.data?.kind === 'assistant/message' && isChild(ev.session_id)) {
            childrenRef.current.wanted++;
            queueDetail.schedule();
          }
          // A persisted event makes the session unread again unless it is the one open.
          if (!active) {
            setSessions((list) => {
              const s = list.find((s) => s.id === ev.session_id);
              // Subagents and scheduled runs are not listed. A session that is already first and unread only needs a
              // new time now and then. Neither is worth rendering the app for.
              if (!s || (s === list[0] && !s.seen_at && Date.now() - Date.parse(s.updated_at) < 10_000)) return list;
              const now = new Date().toISOString();
              return list.map((x) => (x === s ? { ...s, updated_at: now, seen_at: undefined } : x)).sort(byRecent);
            });
          } else {
            if (ev.data?.kind === 'assistant/message' || ev.data?.kind === 'run/interrupted') {
              commitRef.current = streamRef.current;
            }
            queueDetail.schedule();
          }
          return;
        }
        case 'pg_notices_updated':
          setNoticesVersion((v) => v + 1);
          return;
        case 'pg_session_status':
          if (isChild(ev.session_id)) childrenRef.current.wanted++;
          else if (!active) return;
          queueDetail.schedule();
          return;
        case 'pg_session_deleted':
          if (ev.session_id) removeFromState(ev.session_id);
          setNoticesVersion((v) => v + 1);
          queueList.schedule();
          if (active) queueDetail.schedule();
          return;
        case 'pg_session_created':
        case 'pg_session_updated':
          queueList.schedule();
          if (active && ev.type !== 'pg_session_created') queueDetail.schedule();
      }
    };

    const drop = connectWS(onEvent, (up, isReconnect) => {
      setConnected(up);
      if (up && isReconnect) {
        setStream(NOTHING);
        commitRef.current = null;
        // Anything may have changed while the socket was down.
        checkRef.current = true;
        childrenRef.current.wanted++;
        setSitesVersion((v) => v + 1);
        setSettingsVersion((v) => v + 1);
        setPluginsVersion((v) => v + 1);
        setNoticesVersion((v) => v + 1);
        setPeerStatusVersion((v) => v + 1);
        setPeersVersion((v) => v + 1);
        queueList.schedule();
        queueDetail.schedule();
      }
    });
    return () => {
      drop();
      queueList.cancel();
      queueDetail.cancel();
      for (const timer of typingPruneTimers.current.values()) window.clearTimeout(timer);
      typingPruneTimers.current.clear();
      setPeerTyping({});
    };
  }, [ready, refreshDetail, refreshSessions, removeFromState, nextPeerEventAt]);

  return { sessions, approvals, loaded, detail, loadingOlder, loadOlder, loadError, preload, live, schedulesVersion, sitesVersion, settingsVersion, pluginsVersion, noticesVersion, peersVersion, peerStatusVersion, lastPeerMessage, lastPeerError, peerTyping, connected, refreshSessions, refreshDetail, deleteSession };
}
