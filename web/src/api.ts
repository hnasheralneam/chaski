import type { RequestHeader, SearchHit, Session, SessionDetail, StreamEvent } from './types';

export class UnauthorizedError extends Error {}

async function req<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetch(path, {
    credentials: 'same-origin',
    headers: { 'Content-Type': 'application/json', ...(init?.headers || {}) },
    ...init,
  });
  if (res.status === 401) throw new UnauthorizedError('unauthorized');
  if (!res.ok) {
    const err = await res.json().catch(() => ({ error: res.statusText }));
    throw new Error(err.error || res.statusText);
  }
  return res.json();
}

export const api = {
  authStatus: () => req<{ required: boolean; authorized: boolean }>('/api/auth/status'),
  login: (token: string) => req<{ ok: boolean }>('/api/auth/login', { method: 'POST', body: JSON.stringify({ token }) }),
  listSessions: (includeArchived = false) =>
    req<{ sessions: Session[] }>(`/api/sessions${includeArchived ? '?include_archived=true' : ''}`),
  createSession: (model_alias?: string) => req<Session>('/api/sessions', { method: 'POST', body: JSON.stringify({ model_alias }) }),
  getSession: (id: string) => req<SessionDetail>(`/api/sessions/${id}`),
  patchSession: (id: string, body: { title?: string; model_alias?: string; archived?: boolean }) =>
    req<Session>(`/api/sessions/${id}`, { method: 'PATCH', body: JSON.stringify(body) }),
  deleteSession: (id: string) =>
    req<{ ok: boolean }>(`/api/sessions/${id}`, { method: 'DELETE' }),
  sendMessage: (id: string, text: string, mode: 'queue' | 'interrupt') =>
    req(`/api/sessions/${id}/messages`, { method: 'POST', body: JSON.stringify({ text, mode }) }),
  editQueue: (id: string, qid: string, text: string) =>
    req(`/api/sessions/${id}/queue/${qid}`, { method: 'PATCH', body: JSON.stringify({ text }) }),
  deleteQueue: (id: string, qid: string) =>
    req(`/api/sessions/${id}/queue/${qid}`, { method: 'DELETE' }),
  stopSession: (id: string) => req(`/api/sessions/${id}/stop`, { method: 'POST' }),
  compactSession: (id: string) => req(`/api/sessions/${id}/compact`, { method: 'POST' }),
  reloadTools: (id: string) => req<RequestHeader>(`/api/sessions/${id}/reload-tools`, { method: 'POST' }),
  search: (q: string) => req<{ hits: SearchHit[] }>(`/api/search?q=${encodeURIComponent(q)}`),
  wikiList: () => req<{ pages: string[] }>('/api/wiki'),
  wikiRead: (slug: string) => req<{ slug: string; content: string }>(`/api/wiki/${encodeURIComponent(slug)}`),
  wikiWrite: (slug: string, content: string) =>
    req(`/api/wiki/${encodeURIComponent(slug)}`, { method: 'PUT', body: JSON.stringify({ content }) }),
  wikiDelete: (slug: string) => req(`/api/wiki/${encodeURIComponent(slug)}`, { method: 'DELETE' }),
  wikiHistory: (slug: string) => req<{ commits: { hash: string; date: string; message: string }[] }>(`/api/wiki/${encodeURIComponent(slug)}/history`),
  wikiDiff: (hash: string) => req<{ diff: string }>(`/api/wiki-diff/${encodeURIComponent(hash)}`),
  getPrompt: () => req<{ content: string }>('/api/config/system-prompt'),
  putPrompt: (content: string) => req('/api/config/system-prompt', { method: 'PUT', body: JSON.stringify({ content }) }),
  getTools: () => req<RequestHeader>('/api/config/tools'),
  getModels: () => req<{ default_alias: string; models: Record<string, { model: string; context_window: number }> }>('/api/config/models'),
  getSettings: () => req<{ auto_title_mode: 'start' | 'completion' | 'off' }>('/api/config/settings'),
  putSettings: (auto_title_mode: 'start' | 'completion' | 'off') =>
    req<{ auto_title_mode: 'start' | 'completion' | 'off' }>('/api/config/settings', {
      method: 'PUT',
      body: JSON.stringify({ auto_title_mode }),
    }),
};

export function connectWS(
  onEvent: (ev: StreamEvent) => void,
  onStatus: (connected: boolean, isReconnect: boolean) => void,
): () => void {
  let closed = false;
  let openedBefore = false;
  let ws: WebSocket | null = null;
  let timer: number | undefined;

  const open = () => {
    if (closed) return;
    const proto = location.protocol === 'https:' ? 'wss:' : 'ws:';
    ws = new WebSocket(`${proto}//${location.host}/api/ws`);
    ws.onopen = () => {
      if (closed) return;
      onStatus(true, openedBefore);
      openedBefore = true;
    };
    ws.onmessage = (e) => {
      if (closed) return;
      try {
        onEvent(JSON.parse(e.data));
      } catch {
        // ignore malformed frame
      }
    };
    ws.onclose = () => {
      if (closed) return;
      onStatus(false, openedBefore);
      timer = window.setTimeout(open, 1500);
    };
  };
  open();

  return () => {
    closed = true;
    if (timer) clearTimeout(timer);
    ws?.close();
  };
}
