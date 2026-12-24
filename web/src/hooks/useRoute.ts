import { useCallback, useEffect, useState } from 'react';
import type { View } from '../components/NavRail';

interface Route {
  view: View;
  sessionId: string | null;
}

const VIEWS: View[] = ['tasks', 'wiki', 'tools', 'usage', 'settings'];

/** Hash routes: #/chat, #/chat/<session id>, and #/<view> for the other views. */
function parse(): Route {
  const [, view, id] = location.hash.split('/');
  const other = VIEWS.find((v) => v === view);
  if (other) return { view: other, sessionId: null };
  return { view: 'chat', sessionId: id || null };
}

export function useRoute() {
  const [route, setRoute] = useState<Route>(parse);

  useEffect(() => {
    // The other views keep the open session, so returning to chat restores it.
    const onHash = () => setRoute((prev) => {
      const next = parse();
      return next.view === 'chat' ? next : { ...next, sessionId: prev.sessionId };
    });
    window.addEventListener('hashchange', onHash);
    return () => window.removeEventListener('hashchange', onHash);
  }, []);

  const navigate = useCallback((view: View, sessionId?: string | null) => {
    const id = sessionId === undefined ? route.sessionId : sessionId;
    location.hash = view === 'chat' && id ? `/chat/${id}` : `/${view}`;
  }, [route.sessionId]);

  return { ...route, navigate };
}
