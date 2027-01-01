import type { Picture } from './theme/appearance';
import type { DiscoveredModel } from './lib/models';
import type { DiscordStatus, Endpoint, Settings, SettingsResponse } from './lib/settings';
import type { Attachment, ConnectedDevice, DeviceDirListing, DeviceFileRead, FileChange, LocalFolder, McpServer, McpStatus, Notice, PeerAttachment, PeerChannel, PeerGrant, PeerMember, PeerMessage, PeerRequest, PeerServer, PendingApproval, PluginCallResult, PluginCatalog, PluginGrant, PluginSummary, PluginUI, QuestionAnswer, SavedCredential, RequestHeader, Schedule, ScheduleRun, SearchHit, ServerProblem, ServerStats, Session, SessionDetail, SessionEvent, SharedPageInfo, SharedSpace, Site, SiteListResponse, SitePeerGrant, SiteVersion, StreamEvent, Usage } from './types';

export interface BootstrapResponse {
  auth: { required: boolean; authorized: boolean };
  settings?: SettingsResponse;
  sessions?: Session[];
  approvals?: PendingApproval[];
  plugins?: PluginSummary[];
  notices?: Notice[];
  groups_unread?: number;
  updates?: UpdateStatus;
}

export interface UpgradeStatus {
  state: 'idle' | 'downloading' | 'waiting' | 'restarting' | 'failed';
  target?: string;
  active_sessions?: number;
  interrupt?: boolean;
  message?: string;
  error?: string;
}

export interface UpdateStatus {
  installed: string;
  channel: string;
  state: 'checking' | 'disabled' | 'unknown' | 'current' | 'available';
  repo?: string;
  mode?: 'direct' | 'container';
  available?: string;
  patch?: string;
  notes?: string;
  checked?: string;
  failed?: boolean;
  automatic: boolean;
  /** Why automatic patches cannot be switched here. */
  automatic_blocked?: string;
  /** Chaski Enterprise updates this instance. */
  managed?: boolean;
  pin?: string;
  outcome?: string;
  upgrade_command?: string;
  upgrade?: UpgradeStatus;
}

export interface NewSession {
  model_alias?: string;
  workspace_path?: string;
  local_folders?: LocalFolder[];
  effort?: string;
  approval?: string;
}

export interface OutgoingMessage {
  text: string;
  /** While Chaski works: after the run ends, with the next tool call, or by stopping the run. */
  mode: 'queue' | 'steer' | 'interrupt';
  attachments?: Attachment[];
  /** Takes back this earlier message, and everything after it, first. */
  replace_seq?: number;
}

export interface Folders {
  path: string;
  parent: string;
  folders: string[];
  default: string;
}

/** A model service from the public list. */
export interface Provider {
  id: string;
  name: string;
  /** May hold ${NAME} parts to fill in. */
  base_url: string;
  doc?: string;
  /** What the service calls its key. */
  key_name?: string;
  popular: boolean;
}

/** How the last import went; `before` is the backup of what was there until then. */
export interface ImportResult { at: string; error?: string; before?: string }

export type ScheduleInput = Partial<Pick<Schedule, 'title' | 'kind' | 'prompt' | 'command' | 'cron' | 'model_alias' | 'workspace_path' | 'enabled'>> & { at?: string };

export class UnauthorizedError extends Error {}

/** A request the server answered with an error. */
export class ApiError extends Error {
  constructor(readonly status: number, message: string) { super(message); }
}

/** Fetches, and says plainly when there is no connection. */
async function reach(path: string, init: RequestInit): Promise<Response> {
  try {
    return await fetch(path, init);
  } catch (e) {
    if (init.signal?.aborted) throw e;
    throw new Error('Chaski cannot be reached. Check that it is running and that you are connected.');
  }
}

async function req<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await reach(path, {
    credentials: 'same-origin',
    ...init,
    headers: { 'Content-Type': 'application/json', ...(init?.headers || {}) },
  });
  if (res.status === 401) throw new UnauthorizedError('unauthorized');
  if (!res.ok) {
    const err = await res.json().catch(() => ({ error: res.statusText }));
    throw new ApiError(res.status, err.error || res.statusText);
  }
  return res.json();
}

export const api = {
  async upgradeWorkspace() {
    const signal = AbortSignal.timeout(120000);
    await req('/console/api/my/instance/upgrade', { method: 'POST', signal });
    while (!signal.aborted) {
      const status = await req<{ ready: boolean; error?: string }>('/console/api/my/ready', { signal, cache: 'no-store' });
      if (status.error) throw new Error(status.error);
      if (status.ready) return;
      await new Promise(resolve => setTimeout(resolve, 1500));
    }
    throw new Error('Workspace is still starting');
  },
  bootstrap: (includeArchived = false) =>
    req<BootstrapResponse>(`/api/bootstrap${includeArchived ? '?include_archived=true' : ''}`),
  authStatus: () => req<{ required: boolean; authorized: boolean }>('/api/auth/status'),
  login: (token: string) => req<{ ok: boolean }>('/api/auth/login', { method: 'POST', body: JSON.stringify({ token }) }),
  logout: () => req<{ ok: boolean }>('/api/auth/logout', { method: 'POST' }),
  getAuthToken: () => req<{ token: string }>('/api/auth/token'),
  setAuthToken: (token: string) => req<SettingsResponse>('/api/auth/token', { method: 'PUT', body: JSON.stringify({ token }) }),
  listSessions: (includeArchived = false) =>
    req<{ sessions: Session[]; approvals: PendingApproval[] }>(`/api/sessions${includeArchived ? '?include_archived=true' : ''}`),
  createSession: (body: NewSession) => req<Session>('/api/sessions', { method: 'POST', body: JSON.stringify(body) }),
  /** With `after` and `header`, returns only newer events and omits a header the client already has; `check` and `children` also ask for the header-outdated and child-session checks. With `limit`, returns a tail page. */
  getSession: (id: string, after = 0, header = '', limit = 0, around = 0, flags?: { check?: boolean; children?: boolean }) => {
    const q = new URLSearchParams();
    if (after) {
      q.set('after', String(after));
      if (header) q.set('header', header);
      if (flags?.check) q.set('check', '1');
      if (flags?.children) q.set('children', '1');
    } else if (limit) {
      q.set('limit', String(limit));
      if (around) q.set('around', String(around));
    }
    const qs = q.toString();
    return req<SessionDetail>(`/api/sessions/${id}${qs ? `?${qs}` : ''}`);
  },
  /** Loads the page of older active events strictly before `before`. */
  getOlderEvents: (id: string, before: number, limit = 150) =>
    req<{ events: SessionEvent[]; has_more: boolean }>(`/api/sessions/${id}?before=${before}&limit=${limit}`),
  getEventRequest: (id: string, seq: number) =>
    req<{ request: unknown; header_exact: boolean }>(`/api/sessions/${id}/events/${seq}/request`),
  patchSession: (id: string, body: { title?: string; model_alias?: string; archived?: boolean; pinned?: boolean; effort?: string; approval?: string }) =>
    req<Session>(`/api/sessions/${id}`, { method: 'PATCH', body: JSON.stringify(body) }),
  deleteSession: (id: string) =>
    req<{ ok: boolean }>(`/api/sessions/${id}`, { method: 'DELETE' }),
  sendMessage: (id: string, message: OutgoingMessage) =>
    req(`/api/sessions/${id}/messages`, { method: 'POST', body: JSON.stringify(message) }),
  editQueue: (id: string, qid: string, text: string) =>
    req(`/api/sessions/${id}/queue/${qid}`, { method: 'PATCH', body: JSON.stringify({ text }) }),
  deleteQueue: (id: string, qid: string) =>
    req(`/api/sessions/${id}/queue/${qid}`, { method: 'DELETE' }),
  interruptQueue: (id: string, qid: string) =>
    req(`/api/sessions/${id}/queue/${qid}/interrupt`, { method: 'POST' }),
  /** Streams the answer to a side question that is not saved. */
  aside: async (id: string, question: string, signal: AbortSignal, onDelta: (text: string) => void) => {
    const res = await reach(`/api/sessions/${id}/btw`, { method: 'POST', credentials: 'same-origin', signal, headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ question }) });
    if (res.status === 401) throw new UnauthorizedError('unauthorized');
    if (!res.ok) throw new Error((await res.json().catch(() => null))?.error || res.statusText);
    const reader = res.body!.pipeThrough(new TextDecoderStream()).getReader();
    let rest = '';
    try {
      for (;;) {
        const { done, value } = await reader.read();
        if (done) break;
        const lines = (rest + value).split('\n');
        rest = lines.pop()!;
        for (const line of lines.filter(Boolean)) {
          const part: { delta?: string; error?: string } = JSON.parse(line);
          if (part.error) throw new Error(part.error);
          onDelta(part.delta ?? '');
        }
      }
      if (rest.trim()) {
        const part: { delta?: string; error?: string } = JSON.parse(rest.trim());
        if (part.error) throw new Error(part.error);
        onDelta(part.delta ?? '');
      }
    } finally {
      void reader.cancel().catch(() => {});
    }
  },
  backdrop: (source: string, not?: string) => req<Picture>(`/api/backdrop?${new URLSearchParams({ source, not: not ?? '' })}`),
  backdropImage: (id: string) => `/api/backdrop/${id}/image`,
  /** Continues a turn that ended early, keeping the steps it finished. */
  resumeSession: (id: string) => req(`/api/sessions/${id}/resume`, { method: 'POST' }),
  /** Sends the messages that stopping put on hold. */
  sendQueue: (id: string) => req(`/api/sessions/${id}/queue/send`, { method: 'POST' }),
  stopSession: (id: string) => req(`/api/sessions/${id}/stop`, { method: 'POST' }),
  /** Runs what follows /goal: a new goal, or pause, resume, or clear. */
  goal: (id: string, command: string, attachments: Attachment[] = []) =>
    req(`/api/sessions/${id}/goal`, { method: 'POST', body: JSON.stringify({ command, attachments }) }),
  compactSession: (id: string) => req(`/api/sessions/${id}/compact`, { method: 'POST' }),
  reloadTools: (id: string) => req<RequestHeader>(`/api/sessions/${id}/reload-tools`, { method: 'POST' }),
  search: (q: string) => req<{ hits: SearchHit[] }>(`/api/search?q=${encodeURIComponent(q)}`),
  wikiList: () => req<{ pages: string[]; shared?: SharedSpace[]; shared_error?: string }>('/api/wiki'),
  wikiRead: (slug: string) => req<{ slug: string; content: string } & Partial<SharedPageInfo>>(`/api/wiki/${encodeURIComponent(slug)}`),
  /** version is that of the shared page the edit started from, or 0 for a new one. Personal pages have none. */
  /** base is the text a personal page had when the edit started; the write is refused if it has changed since. */
  wikiWrite: (slug: string, content: string, version = 0, base?: string) =>
    req<Partial<SharedPageInfo>>(`/api/wiki/${encodeURIComponent(slug)}`, { method: 'PUT', body: JSON.stringify({ content, version, base }) }),
  wikiDelete: (slug: string) => req(`/api/wiki/${encodeURIComponent(slug)}`, { method: 'DELETE' }),
  wikiHistory: (slug: string) => req<{ commits: { hash: string; date: string; message: string }[] }>(`/api/wiki/${encodeURIComponent(slug)}/history`),
  wikiDiff: (hash: string) => req<{ diff: string }>(`/api/wiki-diff/${encodeURIComponent(hash)}`),
  getPrompt: () => req<{ content: string }>('/api/config/system-prompt'),
  putPrompt: (content: string) => req('/api/config/system-prompt', { method: 'PUT', body: JSON.stringify({ content }) }),
  getTools: () => req<RequestHeader>('/api/config/tools'),
  updates: () => req<UpdateStatus>('/api/updates'),
  checkUpdates: () => req<UpdateStatus>('/api/updates/check', { method: 'POST' }),
  startUpgrade: (body: { interrupt?: boolean; version?: string } = {}) => req<UpdateStatus>('/api/updates/upgrade', { method: 'POST', body: JSON.stringify(body) }),
  cancelUpgrade: () => req<UpdateStatus>('/api/updates/upgrade/cancel', { method: 'POST' }),
  setAutomaticPatches: (on: boolean) => req<UpdateStatus>('/api/updates/automatic', { method: 'PUT', body: JSON.stringify({ on }) }),
  getSettings: () => req<SettingsResponse>('/api/config/settings'),
  discoverModels: (endpoint: string) => req<{ models: DiscoveredModel[] | null }>(`/api/config/models/discover?endpoint=${encodeURIComponent(endpoint)}`),
  providers: () => req<{ providers: Provider[]; /** Why the public list could not be read. */ problem?: string }>('/api/config/providers'),
  /** Adds an endpoint, or changes the one named by `id`. The server saves it only if the service answers. */
  saveEndpoint: (id: string, body: { provider: string; name: string; base_url: string; api_key: string }) =>
    req<{ id: string; endpoints: Endpoint[]; models: DiscoveredModel[] | null }>(`/api/config/endpoints${id ? `/${encodeURIComponent(id)}` : ''}`, { method: id ? 'PUT' : 'POST', body: JSON.stringify(body) }),
  /** Asks a model for a short answer, before it is saved. */
  testModel: (endpoint: string, model: string, signal?: AbortSignal) =>
    req<{ reply: string }>('/api/config/models/test', { method: 'POST', body: JSON.stringify({ endpoint, model }), signal }),
  removeEndpoint: (id: string) => req<SettingsResponse>(`/api/config/endpoints/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  putSettings: (settings: Settings) => req<SettingsResponse>('/api/config/settings', { method: 'PUT', body: JSON.stringify(settings) }),
  patchSettings: (patch: Partial<Settings>) => req<SettingsResponse>('/api/config/settings', { method: 'PUT', body: JSON.stringify(patch) }),
  getDiscord: () => req<DiscordStatus>('/api/config/discord'),
  saveDiscord: (body: { bot_token?: string; channel_id: string }) =>
    req<DiscordStatus>('/api/config/discord', { method: 'PUT', body: JSON.stringify(body) }),
  removeDiscord: () => req<DiscordStatus>('/api/config/discord', { method: 'DELETE' }),

  /** The state a file is in now; it differs after every change. */
  fileVersion: async (sessionId: string, path: string): Promise<string> => {
    const res = await reach(fileURL(sessionId, path), { method: 'HEAD', credentials: 'same-origin', cache: 'no-store' });
    if (!res.ok) throw new ApiError(res.status, 'The file cannot be read');
    return versionOf(res);
  },
  readFile: async (sessionId: string, path: string): Promise<{ data: ArrayBuffer; version: string }> => {
    const res = await reach(fileURL(sessionId, path), { credentials: 'same-origin', cache: 'no-cache' });
    if (res.status === 401) throw new UnauthorizedError('unauthorized');
    if (!res.ok) throw new ApiError(res.status, (await res.json().catch(() => null))?.error || 'The file cannot be read');
    return { data: await res.arrayBuffer(), version: versionOf(res) };
  },
  upload: (file: File) =>
    req<Attachment>(`/api/uploads?name=${encodeURIComponent(file.name)}`, { method: 'POST', body: file, headers: { 'Content-Type': 'application/octet-stream' } }),
  decide: (id: string, decision: Decision, note = '', answers?: QuestionAnswer[]) =>
    req(`/api/approvals/${id}`, { method: 'POST', body: JSON.stringify({ decision, note, ...(answers ? { answers } : {}) }) }),
  saveCredential: (id: string, values: Record<string, string>) =>
    req(`/api/approvals/${id}/credential`, { method: 'POST', body: JSON.stringify({ values }) }),
  credentials: () => req<{ credentials: SavedCredential[] }>('/api/credentials'),
  removeCredential: (name: string) => req(`/api/credentials/${encodeURIComponent(name)}`, { method: 'DELETE' }),
  killJob: (id: string, jobId: string) => req(`/api/sessions/${id}/jobs/${jobId}`, { method: 'DELETE' }),
  branch: (id: string, seq: number) => req<Session>(`/api/sessions/${id}/branch`, { method: 'POST', body: JSON.stringify({ seq }) }),
  changes: (id: string) => req<{ changes: FileChange[] }>(`/api/sessions/${id}/changes`),
  undoChange: (c: FileChange) => req(`/api/sessions/${c.session_id}/changes/${c.seq}/undo`, { method: 'POST' }),
  folders: (path: string) => req<Folders>(`/api/folders?path=${encodeURIComponent(path)}`),
  pickFolder: (initial: string) =>
    req<{ available: boolean; path?: string; cancelled?: boolean }>('/api/folders/pick', {
      method: 'POST',
      body: JSON.stringify({ initial }),
    }),
  devices: () => req<ConnectedDevice[]>('/api/devices'),
  pickDeviceFolder: (deviceId: string, initial = '') =>
    req<{ cancelled: boolean; path?: string; client_id?: string; computer_name?: string; device_id?: string }>(`/api/devices/${encodeURIComponent(deviceId)}/pick-folder`, {
      method: 'POST',
      body: JSON.stringify({ initial }),
    }),
  listDeviceDir: (deviceId: string, path: string) =>
    req<DeviceDirListing>(`/api/devices/${encodeURIComponent(deviceId)}/dir?path=${encodeURIComponent(path)}`),
  readDeviceFile: (deviceId: string, path: string, offset = 1, limit = 400) =>
    req<DeviceFileRead>(`/api/devices/${encodeURIComponent(deviceId)}/file?path=${encodeURIComponent(path)}&offset=${offset}&limit=${limit}`),
  addSessionFolder: (sessionId: string, folder: LocalFolder) =>
    req<Session>(`/api/sessions/${encodeURIComponent(sessionId)}/folders`, {
      method: 'POST',
      body: JSON.stringify(folder),
    }),
  removeSessionFolder: (sessionId: string, folder: LocalFolder) =>
    req<Session>(`/api/sessions/${encodeURIComponent(sessionId)}/folders?client_id=${encodeURIComponent(folder.client_id)}&path=${encodeURIComponent(folder.path)}`, {
      method: 'DELETE',
    }),

  schedules: () => req<{ schedules: Schedule[] | null; time_zone: string }>('/api/schedules'),
  saveSchedule: (body: ScheduleInput, id?: string) =>
    req<Schedule>(`/api/schedules${id ? `/${id}` : ''}`, { method: id ? 'PUT' : 'POST', body: JSON.stringify(body) }),
  deleteSchedule: (id: string) => req(`/api/schedules/${id}`, { method: 'DELETE' }),
  runSchedule: (id: string) => req(`/api/schedules/${id}/run`, { method: 'POST' }),
  scheduleRuns: (id: string) => req<{ runs: ScheduleRun[] | null }>(`/api/schedules/${id}/runs`),

  usage: (days: number) =>
    req<Usage>(`/api/usage?days=${days}&zone=${encodeURIComponent(Intl.DateTimeFormat().resolvedOptions().timeZone)}`),

  /** The server's recent problems, newest first, and where its log is. */
  lastImport: () => req<{ last_import: ImportResult | null }>('/api/backup', { cache: 'no-store' }).then((r) => r.last_import),
  /** Uploads a backup. Chaski restarts to put it in place. */
  importBackup: (file: File) => req('/api/backup/import', { method: 'POST', body: file, headers: { 'Content-Type': 'application/zip' } }),
  logs: () => req<{ problems: ServerProblem[]; path: string }>('/api/logs'),
  serverStats: () => req<ServerStats>('/api/server/stats', { cache: 'no-store' }),

  mcpServers: () => req<{ servers: McpStatus[] }>('/api/mcp'),
  saveMcp: (name: string, server: McpServer) =>
    req<{ servers: McpStatus[] }>(`/api/mcp/${encodeURIComponent(name)}`, { method: 'PUT', body: JSON.stringify(server) }),
  removeMcp: (name: string) => req<{ servers: McpStatus[] }>(`/api/mcp/${encodeURIComponent(name)}`, { method: 'DELETE' }),

  /** Rescans the plugins folder. */
  plugins: () => req<{ plugins: PluginSummary[] }>('/api/plugins'),
  pluginCatalog: (refresh = false) =>
    req<PluginCatalog>(`/api/plugins/catalog${refresh ? '?refresh=1' : ''}`),
  /** Newer versions of installed plugins, by plugin. Empty when update checks are turned off. */
  pluginUpdates: () => req<{ updates: Record<string, string> }>('/api/plugins/updates'),
  installPlugin: (id: string) =>
    req<{ plugins: PluginSummary[] }>('/api/plugins/install', { method: 'POST', body: JSON.stringify({ id }) }),
  removePlugin: (id: string) =>
    req<{ plugins: PluginSummary[] }>(`/api/plugins/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  /** Turns a plugin on or off, or replaces what it may reach. The server refuses addresses it does not ask for now. */
  updatePlugin: (id: string, change: { enabled?: boolean; approve?: PluginGrant }) =>
    req<{ plugins: PluginSummary[] }>(`/api/plugins/${encodeURIComponent(id)}`, { method: 'PUT', body: JSON.stringify(change) }),
  pluginUI: (id: string) => req<PluginUI>(`/api/plugins/${encodeURIComponent(id)}/ui`),
  /**
   * Runs a page action. With a file it works on that file only, and fails if the file is not in the given version. With
   * a chat it runs in the folder of that session.
   */
  callPlugin: (id: string, action: string, args: unknown = {}, on?: { session: string; path: string; version: string } | { chat: string }) =>
    req<PluginCallResult>(`/api/plugins/${encodeURIComponent(id)}/call/${encodeURIComponent(action)}${on ? `?${new URLSearchParams(on)}` : ''}`, { method: 'POST', body: JSON.stringify(args ?? {}) }),

  notices: () => req<{ notices: Notice[] }>('/api/notices'),
  readNotices: (ids: number[]) => req('/api/notices/read', { method: 'POST', body: JSON.stringify({ ids }) }),
  dismissNotices: (ids: number[]) => req('/api/notices/dismiss', { method: 'POST', body: JSON.stringify({ ids }) }),
  restoreNotices: (ids: number[]) => req('/api/notices/restore', { method: 'POST', body: JSON.stringify({ ids }) }),
  pushKey: () => req<{ key: string }>('/api/push/key'),
  pushSubscribe: (sub: { endpoint: string; p256dh: string; auth: string }) =>
    req('/api/push/subscriptions', { method: 'POST', body: JSON.stringify(sub) }),
  pushUnsubscribe: (endpoint: string) => req('/api/push/subscriptions', { method: 'DELETE', body: JSON.stringify({ endpoint }) }),
  pushTest: () => req('/api/push/test', { method: 'POST' }),

  peerServers: () => req<{ identity_id: string; servers: PeerServer[]; total_unread?: number; managed_chat_url?: string }>('/api/peers/servers'),
  peerJoinServer: (invite_url: string, display_name: string) =>
    req<PeerServer>('/api/peers/servers/join', { method: 'POST', body: JSON.stringify({ invite_url, display_name }) }),
  peerRejoinManaged: () => req<PeerServer>('/api/peers/servers/rejoin-managed', { method: 'POST' }),
  peerUpdateServer: (id: string, patch: Partial<Pick<PeerServer, 'name' | 'mode' | 'default_activation' | 'model_alias' | 'enabled' | 'daily_turn_limit'>>) =>
    req<PeerServer>(`/api/peers/servers/${id}`, { method: 'PATCH', body: JSON.stringify(patch) }),
  peerLeaveServer: (id: string) => req(`/api/peers/servers/${id}`, { method: 'DELETE' }),
  peerChannels: (serverId: string) => req<{ channels: PeerChannel[]; members: PeerMember[] }>(`/api/peers/servers/${serverId}/channels`),
  peerCreateChannel: (serverId: string, body: { kind: 'channel' | 'dm'; name?: string; peer_member_id?: string }) =>
    req<PeerChannel>(`/api/peers/servers/${serverId}/channels`, { method: 'POST', body: JSON.stringify(body) }),
  peerMessages: (channelId: string, source?: number) =>
    req<{ channel: PeerChannel; messages: PeerMessage[]; effective_grants: string[]; pending_requests: PeerRequest[] }>(`/api/peers/channels/${channelId}/messages${source ? "?source=" + source : ""}`),
  peerSendMessage: (channelId: string, body: string, mode: 'human' | 'agent' = 'human', attachments?: PeerAttachment[]) =>
    req(`/api/peers/channels/${channelId}/messages`, { method: 'POST', body: JSON.stringify({ body, mode, attachments }) }),
  peerSendCredential: (
    channelId: string,
    payload: { name: string; note?: string; fields: { name: string; value: string; secret: boolean }[] },
  ) =>
    req(`/api/peers/channels/${channelId}/credential`, { method: 'POST', body: JSON.stringify(payload) }),
  peerSaveCredential: (channelId: string, msgId: string, name?: string) =>
    req<{ ok: boolean; name: string }>(`/api/peers/channels/${channelId}/messages/${msgId}/credential/save`, {
      method: 'POST',
      body: JSON.stringify({ name: name ?? '' }),
    }),
  peerMarkRead: (channelId: string, seq?: number) =>
    req(`/api/peers/channels/${channelId}/read`, { method: 'POST', body: JSON.stringify({ seq: seq ?? 0 }) }),
  peerTyping: (channelId: string, active: boolean) =>
    req(`/api/peers/channels/${channelId}/typing`, { method: 'POST', body: JSON.stringify({ active }) }),
  peerUploadAttachment: async (serverId: string, file: File): Promise<PeerAttachment> => {
    const fd = new FormData();
    fd.append('file', file);
    const res = await reach(`/api/peers/servers/${serverId}/attachments`, { method: 'POST', credentials: 'same-origin', body: fd });
    if (res.status === 401) throw new UnauthorizedError('unauthorized');
    if (!res.ok) throw new ApiError(res.status, (await res.text()) || `HTTP ${res.status}`);
    return res.json();
  },
  peerAttachmentURL: (serverId: string, attId: string) => `/api/peers/servers/${serverId}/attachments/${attId}`,
  peerUpdateChannel: (channelId: string, body: { activation?: string; mark_seen?: boolean }) =>
    req(`/api/peers/channels/${channelId}`, { method: 'PATCH', body: JSON.stringify(body) }),
  peerGrants: (opts?: { server_id?: string; slug?: string }) => {
    const q = new URLSearchParams();
    if (opts?.server_id) q.set('server_id', opts.server_id);
    if (opts?.slug) q.set('slug', opts.slug);
    const qs = q.toString();
    return req<{ grants: PeerGrant[] }>(`/api/peers/grants${qs ? `?${qs}` : ''}`);
  },
  peerCreateGrant: (body: { server_id: string; scope_type: 'server' | 'channel' | 'user'; scope_id?: string; wiki_slug: string }) =>
    req<PeerGrant>('/api/peers/grants', { method: 'POST', body: JSON.stringify(body) }),
  peerRevokeGrant: (grantId: string) => req(`/api/peers/grants/${grantId}`, { method: 'DELETE' }),
  peerResolveRequest: (requestId: string, body: { action: string; slugs?: string[]; custom_text?: string }) =>
    req(`/api/peers/requests/${requestId}/resolve`, { method: 'POST', body: JSON.stringify(body) }),

  sites: () => req<SiteListResponse>('/api/sites'),
  getSite: (id: string) => req<Site>(`/api/sites/${encodeURIComponent(id)}`),
  createSite: (body: { id: string; session_id?: string; title: string; description?: string; kind: 'static' | 'server'; root_dir?: string; port?: number; spa_fallback?: boolean; visibility?: 'private' | 'public' }) =>
    req<Site>('/api/sites', { method: 'POST', body: JSON.stringify(body) }),
  updateSite: (id: string, body: { title?: string; description?: string; visibility?: 'private' | 'public'; spa_fallback?: boolean }) =>
    req<Site>(`/api/sites/${encodeURIComponent(id)}`, { method: 'PATCH', body: JSON.stringify(body) }),
  deleteSite: (id: string) => req(`/api/sites/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  /** Newest first. current is the version the files match now, or 0 if they changed since. */
  siteVersions: (id: string) => req<{ versions: SiteVersion[]; current: number }>(`/api/sites/${encodeURIComponent(id)}/versions`),
  restoreSiteVersion: (id: string, version: number) => req<Site>(`/api/sites/${encodeURIComponent(id)}/versions/${version}/restore`, { method: 'POST' }),
  shareSitePeer: (id: string, body: { channel_id: string; mode: 'view' | 'edit'; note?: string }) =>
    req<{ ok: boolean; url: string; mode: 'view' | 'edit'; grant: SitePeerGrant }>(`/api/sites/${encodeURIComponent(id)}/share-peer`, { method: 'POST', body: JSON.stringify(body) }),
  deleteSiteGrant: (id: string, grantId: string) =>
    req(`/api/sites/${encodeURIComponent(id)}/grants/${encodeURIComponent(grantId)}`, { method: 'DELETE' }),
};

export type Decision = 'allow' | 'session' | 'always' | 'deny' | 'answer';

export const blobURL = (a: Attachment) => `/api/blobs/${a.sha256}`;
const versionOf = (res: Response) => (res.headers.get('ETag') ?? '').replace(/^W\/|"/g, '');
export const fileURL = (sessionId: string, path: string) => `/api/sessions/${sessionId}/file?path=${encodeURIComponent(path)}`;
export const backupURL = '/api/backup/export';
export const exportURL = (sessionId: string, format: 'md' | 'json') => `/api/sessions/${sessionId}/export?format=${format}`;


const RECONNECT_MIN_MS = 500;
const RECONNECT_MAX_MS = 30_000;

export function connectWS(
  onEvent: (ev: StreamEvent) => void,
  onStatus: (connected: boolean, isReconnect: boolean) => void,
): () => void {
  let closed = false;
  let openedBefore = false;
  let ws: WebSocket | null = null;
  let timer: number | undefined;
  let delay = RECONNECT_MIN_MS;

  const open = () => {
    if (closed) return;
    const proto = location.protocol === 'https:' ? 'wss:' : 'ws:';
    ws = new WebSocket(`${proto}//${location.host}/api/ws`);
    ws.onopen = () => {
      if (closed) return;
      delay = RECONNECT_MIN_MS;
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
      // Back off, and spread retries out so several tabs do not come back at once.
      timer = window.setTimeout(open, delay * (0.5 + Math.random() / 2));
      delay = Math.min(delay * 2, RECONNECT_MAX_MS);
    };
  };
  // After a change of network the old connection can look alive for minutes.
  const reopen = () => {
    clearTimeout(timer);
    delay = RECONNECT_MIN_MS;
    if (ws) {
      ws.onopen = ws.onmessage = ws.onclose = null;
      ws.close();
    }
    open();
  };
  window.addEventListener('online', reopen);
  open();

  return () => {
    closed = true;
    window.removeEventListener('online', reopen);
    if (timer) clearTimeout(timer);
    ws?.close();
  };
}
