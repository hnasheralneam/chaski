import { useEffect, useRef } from 'react';
import { chimeFor } from '../lib/chime';
import type { PendingApproval } from '../types';

/** Shows in the tab title, on the app's icon, and with a sound that approvals are waiting. */
export function useAttention(approvals: PendingApproval[], loaded: boolean, place = '', unread = 0) {
  const known = useRef<Set<string> | null>(null);
  useEffect(() => {
    if (!loaded) return;
    const fresh = approvals.filter((a) => known.current && !known.current.has(a.id));
    known.current = new Set(approvals.map((a) => a.id));
    if (fresh.length) chimeFor(fresh[fresh.length - 1].id);
  }, [approvals, loaded]);

  const n = approvals.length;
  useEffect(() => {
    const base = place ? `${place} · Chaski` : 'Chaski';
    document.title = n ? `(${n}) Needs approval · ${base}` : unread ? `(${unread}) ${base}` : base;
    (n ? navigator.setAppBadge?.(n) : navigator.clearAppBadge?.())?.catch(() => undefined);
  }, [n, place, unread]);
}
