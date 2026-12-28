import type { View } from '../components/NavRail';

export interface Route {
  view: View;
  sessionId: string | null;
  pluginId: string | null;
}

const VIEWS: View[] = ['groups', 'sites', 'tasks', 'wiki', 'tools', 'usage', 'settings'];

/** Hash routes: #/chat, #/chat/<session id>, #/plugin/<id>, and #/<view> for the other views. */
export function parseRoute(hash: string): Route {
  const [, view, id] = hash.split('/');
  // Plugin IDs need no escaping, so an odd one just names a plugin that does not exist.
  if (view === 'plugin' && id) return { view: 'plugin', sessionId: null, pluginId: id };
  const other = VIEWS.find((v) => v === view);
  if (other) return { view: other, sessionId: null, pluginId: null };
  return { view: 'chat', sessionId: view === 'chat' && id ? id : null, pluginId: null };
}
