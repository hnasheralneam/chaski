import { useCallback, useEffect, useState } from 'react';
import type { View } from '../components/NavRail';
import { parseRoute, type Route } from '../lib/route';

export function useRoute() {
  const [route, setRoute] = useState<Route>(() => parseRoute(location.hash));

  useEffect(() => {
    // The other views keep the open session, so returning to chat restores it.
    const onHash = () => setRoute((prev) => {
      const next = parseRoute(location.hash);
      return next.view === 'chat' ? next : { ...next, sessionId: prev.sessionId };
    });
    window.addEventListener('hashchange', onHash);
    return () => window.removeEventListener('hashchange', onHash);
  }, []);

  const navigate = useCallback((view: View, id?: string | null) => {
    if (view === 'plugin' && id) {
      location.hash = `/plugin/${id}`;
      return;
    }
    const sid = id === undefined ? route.sessionId : id;
    location.hash = view === 'chat' && sid ? `/chat/${sid}` : `/${view}`;
  }, [route.sessionId]);

  return { ...route, navigate };
}
