import { useCallback, useEffect, useState } from 'react';
import type { View } from '../components/NavRail';

interface Route {
  view: View;
  sessionId: string | null;
}

/** Hash routes: #/chat, #/chat/<session id>, #/wiki, #/tools. */
function parse(): Route {
  const [, view, id] = location.hash.split('/');
  if (view === 'wiki' || view === 'tools') return { view, sessionId: null };
  return { view: 'chat', sessionId: id || null };
}

export function useRoute() {
  const [route, setRoute] = useState<Route>(parse);

  useEffect(() => {
    // Wiki and Tools keep the open session, so returning to chat restores it.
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
