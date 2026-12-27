import { useCallback, useEffect, useRef, useState } from 'react';
import { api } from '../api';
import type { Notice } from '../types';

/** What the user was notified about. Notices about the session being looked at are read at once. */
export function useNotices(
  ready: boolean,
  version: number,
  viewing: string | null,
  onError: (e: unknown) => void,
  initial?: Notice[] | null,
) {
  const [notices, setNotices] = useState<Notice[]>([]);
  const latest = useRef(0);
  const hydratedRef = useRef(false);

  useEffect(() => {
    if (!initial || hydratedRef.current) return;
    hydratedRef.current = true;
    setNotices(initial);
  }, [initial]);

  const refresh = useCallback(async () => {
    const run = ++latest.current;
    try {
      const r = await api.notices();
      if (run === latest.current) setNotices(r.notices);
    } catch (e) {
      onError(e);
    }
  }, [onError]);

  useEffect(() => {
    if (!ready) return;
    if (hydratedRef.current && version === 0) {
      hydratedRef.current = false;
      return;
    }
    refresh();
  }, [ready, version, refresh]);

  const markRead = useCallback((list: Notice[]) => {
    const ids = list.filter((n) => !n.read_at).map((n) => n.id);
    if (ids.length) api.readNotices(ids).catch(onError); // the server announces the change
  }, [onError]);

  const dismiss = useCallback((list: Notice[]) => {
    const ids = list.map((n) => n.id);
    if (!ids.length) return;
    const idSet = new Set(ids);
    setNotices((prev) => prev.filter((n) => !idSet.has(n.id)));
    api.dismissNotices(ids).catch((e) => {
      onError(e);
      void refresh();
    });
  }, [onError, refresh]);

  const restore = useCallback((list: Notice[]) => {
    const ids = list.map((n) => n.id);
    if (!ids.length) return;
    api.restoreNotices(ids).catch(onError); // the server announces the change
  }, [onError]);

  useEffect(() => {
    if (!viewing) return;
    const look = () => { if (document.hasFocus()) markRead(notices.filter((n) => n.session_id === viewing)); };
    look();
    window.addEventListener('focus', look);
    return () => window.removeEventListener('focus', look);
  }, [notices, viewing, markRead]);

  return { notices, unread: notices.filter((n) => !n.read_at).length, refresh, markRead, dismiss, restore };
}
