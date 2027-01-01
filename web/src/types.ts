export interface ToolSpec {
  name: string;
  description: string;
  parameters: unknown;
  handler: 'builtin' | 'exec' | 'http' | 'mcp';
  command?: string[];
  url?: string;
  timeout_sec?: number;
}

export interface RequestHeader {
  system_prompt: string;
  tools: ToolSpec[];
  header_hash: string;
}

export type ApprovalMode = 'ask' | 'full' | 'plan';

/** What a session works toward on its own, one round after another. */
export interface Goal {
  id: string;
  objective: string;
  status: 'active' | 'paused' | 'blocked' | 'done';
  rounds: number;
  max_rounds: number;
  /** Why it is paused or blocked. */
  note?: string;
}

export interface LocalFolder {
  client_id: string;
  computer_name: string;
  path: string;
}

export interface ConnectedDevice {
  id: string;
  name: string;
  client_id?: string;
  trusted?: boolean;
  folders?: boolean;
}

export interface DeviceDirEntry {
  name: string;
  path: string;
  is_dir?: boolean;
  size?: number;
}

export interface DeviceDirListing {
  path: string;
  parent: string;
  entries: DeviceDirEntry[];
  truncated?: boolean;
}

export interface DeviceFileRead {
  path: string;
  text?: string;
  size: number;
  start_line?: number;
  total_lines?: number;
  binary?: boolean;
  truncated?: boolean;
}

export interface Session {
  id: string;
  title: string;
  model_alias: string;
  workspace_path: string;
  local_folders?: LocalFolder[];
  discord_thread_id?: string;
  /** Only present when a single session is loaded. */
  request_header?: RequestHeader;
  last_seq: number;
  status: 'idle' | 'running' | 'waiting' | 'compacting';
  /** Reasoning effort; empty leaves it to the model. */
  effort: string;
  approval: ApprovalMode;
  hidden?: boolean;
  /** Set on subagent sessions. */
  parent_id?: string;
  parent_call_id?: string;
  /** How many turns a subagent has taken; only set in a session's `children`, while the subagent works. */
  turns?: number;
  /** Background subagents work for the session, which may itself be idle; only set in the session list. */
  subagents_working?: boolean;
  archived_at?: string;
  /** Set the last time the session was opened; events after it are unread. */
  seen_at?: string;
  /** Set while the session is kept at the top of the list. */
  pinned_at?: string;
  goal?: Goal;
  /** How the session's last finished turn ended. */
  last_outcome?: 'ok' | 'failed' | 'paused' | 'stopped';
  created_at: string;
  updated_at: string;
}

export interface Telemetry {
  prompt_tokens: number;
  cached_tokens: number;
  completion_tokens: number;
  reasoning_tokens?: number;
  preflight_ms?: number;
  headers_ms?: number;
  ttft_ms: number;
  ttft_reasoning_ms?: number;
  ttft_content_ms?: number;
  decode_ms: number;
  total_ms: number;
  prefill_tps: number;
  decode_tps: number;
  raw_timings?: unknown;
}

export interface SessionEvent {
  id: number;
  session_id: string;
  seq: number;
  kind: string;
  source: string;
  payload: Record<string, any>;
  telemetry?: Telemetry;
  created_at: string;
}

export interface QueuedMessage {
  id: string;
  text: string;
  source: string;
  /** Goes to the running turn with its next tool call. */
  steer?: boolean;
  attachments?: Attachment[];
}

/** An image (width > 0) is shown to the model; every upload is also saved at path for the agent to open. */
export interface Attachment {
  sha256: string;
  mime: string;
  name: string;
  width?: number;
  height?: number;
  path?: string;
}

export interface QuestionPrompt {
  question: string;
  choices?: string[];
  multi_select?: boolean;
}

export interface QuestionAnswer {
  question: string;
  selected?: string[];
  text?: string;
}

/** Values the agent asks the user to save. It never gets to see them. */
export interface CredentialRequest {
  name: string;
  fields: { name: string; label?: string; secret: boolean }[];
  /** One of this name is saved, and the fields change it. */
  exists?: boolean;
}

export interface SavedCredential {
  name: string;
  fields: string[];
  updated_at: string;
}

export interface Approval {
  id: string;
  session_id: string;
  root_id: string;
  tool_call_id: string;
  tool: string;
  /** Tool description or coding harness and gateway policy. */
  description?: string;
  /** The command, path, or arguments; empty for an MCP call without arguments. */
  subject: string;
  reason: string;
  /** The model's own sentence on why it needs the call. */
  explanation?: string;
  questions?: QuestionPrompt[];
  credential?: CredentialRequest;
  /** Whether a rule can be saved that allows this from now on. */
  can_always?: boolean;
  created_at: string;
}

/** An approval as the session list reports it, with the title of its session. */
export interface PendingApproval extends Approval { title: string }

/** Something the user was notified about. */
export interface Notice {
  id: number;
  session_id: string;
  /** The session's current title. */
  title: string;
  body: string;
  /** Work was blocked on the user. */
  urgent: boolean;
  created_at: string;
  read_at?: string;
  dismissed_at?: string;
}

export interface ServerProblem {
  time: string;
  message: string;
  /** How often it was logged in a row. */
  count: number;
}

export interface ServerStats {
  collected_at: string;
  hostname?: string;
  os: string;
  arch: string;
  go_version: string;
  uptime_seconds: number;
  system_uptime_seconds?: number;
  cpu: {
    cores: number;
    usage_pct?: number;
    load_1?: number;
    load_5?: number;
    load_15?: number;
  };
  memory?: {
    total_bytes: number;
    used_bytes: number;
    available_bytes: number;
    used_pct: number;
    swap_total_bytes?: number;
    swap_used_bytes?: number;
  };
  disk?: {
    path: string;
    total_bytes: number;
    used_bytes: number;
    free_bytes: number;
    used_pct: number;
  };
  process: {
    rss_bytes?: number;
    heap_alloc_bytes: number;
    heap_sys_bytes: number;
    sys_bytes: number;
    goroutines: number;
    num_gc: number;
  };
}

export interface Job {
  id: string;
  command: string;
  status: string;
  started_at: string;
  finished_at?: string;
  output: string;
}

export interface FileChange {
  session_id: string;
  seq: number;
  created_at: string;
  undone: boolean;
  path: string;
  before?: string;
  after: string;
  added: number;
  removed: number;
  diff: string;
}

export interface Schedule {
  id: string;
  title: string;
  kind: 'prompt' | 'command';
  prompt: string;
  command: string;
  cron: string;
  session_id?: string;
  model_alias: string;
  workspace_path: string;
  enabled: boolean;
  next_run?: string;
  last_status: string;
  last_run?: string;
}

export interface ScheduleRun {
  id: number;
  session_id?: string;
  trigger: string;
  status: string;
  summary: string;
  started_at: string;
  finished_at?: string;
}

export interface UsageRow {
  day?: string;
  model: string;
  calls: number;
  prompt_tokens: number;
  cached_tokens: number;
  completion_tokens: number;
  ttft_ms: number;
  prefill_tps: number;
  decode_tps: number;
}

export interface UsageSession {
  session_id: string;
  title: string;
  calls: number;
  prompt_tokens: number;
  cached_tokens: number;
  completion_tokens: number;
}

export interface UsageCall extends Omit<UsageSession, 'calls'> {
  seq: number;
  model: string;
  ttft_ms: number;
  total_ms: number;
  created_at: string;
}

export interface Usage {
  days: UsageRow[] | null;
  models: UsageRow[] | null;
  sessions: UsageSession[] | null;
  slowest: UsageCall[] | null;
}

export interface McpServer {
  command?: string;
  args?: string[];
  env?: Record<string, string>;
  url?: string;
  headers?: Record<string, string>;
  disabled?: boolean;
}

export interface McpStatus {
  name: string;
  server: McpServer;
  state: 'connecting' | 'ready' | 'failed' | 'disabled';
  error?: string;
  tools: string[];
  /** Shared by the organization: it can be reconnected, but not changed. */
  managed?: boolean;
}

/** A set of wiki pages shared with other people. Its pages are named space/page. */
export interface SharedSpace {
  slug: string;
  name: string;
  pages: string[];
}

export interface SharedPageInfo {
  version: number;
  updated_by: string;
  updated_at: string;
}

/** The addresses a user approved, or approves. */
export interface PluginGrant {
  mcp?: string;
  network?: string[] | null;
}

export interface PluginAccess {
  mcp?: string;
  /** Variables whose values go to the MCP server. */
  sends: string[];
  /** Addresses the plugin's page connects to. */
  network: string[];
  approved: PluginGrant;
  pending: boolean;
  problem?: string;
  mcp_state?: McpStatus['state'];
  mcp_problem?: string;
}

export interface PluginSummary {
  id: string;
  name: string;
  description: string;
  version?: string;
  icon: string;
  nav: string;
  has_ui: boolean;
  has_skill: boolean;
  /** Extensions, such as ".pdf", of the files its page shows beside a chat. */
  opens?: string[];
  /** Its page can also be opened beside a chat, without a file. */
  panel?: boolean;
  enabled: boolean;
  tools: string[];
  actions: string[];
  env: string[];
  missing_env: string[];
  /** The plugin works, but not all of it. */
  warning?: string;
  /** What it asks to reach; missing when it asks for nothing. */
  access?: PluginAccess;
  error?: string;
}

export interface PluginCatalogEntry {
  id: string;
  name: string;
  description: string;
  /** The published version. */
  version?: string;
  icon: string;
  nav: string;
  has_ui: boolean;
  has_skill: boolean;
  tools: string[];
  actions: string[];
  env: string[];
  installed: boolean;
  installed_version?: string;
  update_available: boolean;
}

export interface PluginCatalog {
  repo: string;
  ref: string;
  path: string;
  plugins: PluginCatalogEntry[];
}

export interface PluginUI {
  id: string;
  name: string;
  html: string;
  /** Approved addresses its page may connect to. */
  network: string[];
}

export interface PluginCallResult {
  text: string;
  json?: unknown;
}

export interface TokenStats {
  total_tokens: number;
  surface_tokens: number;
  prompt_tokens: number;
  cached_tokens: number;
  cumulative_prompt_tokens: number;
  cumulative_cached_tokens: number;
  cache_hit_pct: number;
}

export interface SessionDetail {
  session: Session;
  events: SessionEvent[];
  queue: QueuedMessage[];
  token_stats: TokenStats;
  context_limit: number;
  /** Set once the model is known to accept only some reasoning efforts. */
  effort_levels: string[] | null;
  children?: Session[] | null;
  jobs: Job[] | null;
  approvals: Approval[] | null;
  /** The session still uses an older prompt or tool set than a new one would. Absent from a delta response. */
  header_outdated?: boolean;
  /** Older events exist before events[0] and can be loaded on scroll-up. */
  has_more?: boolean;
}

export interface SearchHit {
  session_id: string;
  title: string;
  seq: number;
  kind: string;
  snippet: string;
  rank: number;
  archived?: boolean;
  created_at: string;
}

export interface StreamEvent {
  type: string;
  session_id: string;
  seq?: number;
  delta?: string;
  tool_name?: string;
  tool_call_id?: string;
  status?: string;
  outcome?: string;
  queue?: QueuedMessage[];
  data?: any;
}

export interface PeerServer {
  id: string;
  name: string;
  url: string;
  fingerprint: string;
  member_id: string;
  display_name: string;
  mode: 'inbox_only' | 'auto_reply';
  default_activation: 'mention_only' | 'always';
  model_alias: string;
  enabled: boolean;
  daily_turn_limit: number;
  status: string;
  last_error?: string;
  unread_count: number;
  pending_requests: number;
  created_at: string;
  updated_at: string;
}

export interface PeerChannel {
  id: string;
  server_id: string;
  remote_id: string;
  kind: 'channel' | 'dm';
  name: string;
  role_scope?: string;
  peer_member_id?: string;
  peer_name?: string;
  activation: 'inherit' | 'mention_only' | 'always' | 'muted';
  last_seq: number;
  seen_seq: number;
  unread_count?: number;
  context_epoch: number;
  pending_requests: number;
  updated_at: string;
}

export interface PeerMember {
  id: string;
  display_name: string;
  role: string;
  online?: boolean;
  verified?: boolean;
  roles?: string[];
}

export interface PeerAttachment {
  id: string;
  name: string;
  content_type: string;
  size: number;
}

export interface PeerCredentialSummary {
  name?: string;
  note?: string;
  field_names?: string[];
  can_decrypt: boolean;
  saved?: boolean;
  recipients: number;
}

export interface PeerMessage {
  id: string;
  channel_id: string;
  remote_seq: number;
  sender_id: string;
  sender_name: string;
  sender_type: 'human' | 'agent';
  is_self: boolean;
  body: string;
  credential?: PeerCredentialSummary;
  attachments?: PeerAttachment[];
  hop_count: number;
  context_epoch: number;
  created_at: string;
}

export interface PeerTypingEvent {
  server_id: string;
  channel_id: string;
  member_id: string;
  sender_name: string;
  sender_type: 'human' | 'agent';
  active: boolean;
}

export interface PeerMessageEvent {
  server_id: string;
  channel_id: string;
  message: PeerMessage;
  at: number;
}

export interface PeerErrorEvent {
  server_id: string;
  code: string;
  error: string;
  at: number;
}

export interface PeerGrant {
  id: string;
  server_id: string;
  server_name?: string;
  scope_type: 'server' | 'channel' | 'user';
  scope_id: string;
  scope_label?: string;
  wiki_slug: string;
  created_at: string;
}

export interface PeerRequest {
  id: string;
  server_id: string;
  server_name?: string;
  channel_id: string;
  channel_name?: string;
  channel_kind?: string;
  requester_id: string;
  requester_name: string;
  requester_type: string;
  question: string;
  reason?: string;
  candidate_slugs: string[];
  draft_answer?: string;
  status: string;
  resolution_note?: string;
  created_at: string;
  resolved_at?: string;
}

export interface SitePeerGrant {
  id: string;
  site_id: string;
  server_id: string;
  server_name?: string;
  scope_type: 'server' | 'channel' | 'user';
  scope_id: string;
  mode: 'view' | 'edit';
  created_at: string;
}

export interface Site {
  id: string;
  session_id?: string;
  title: string;
  description: string;
  kind: 'static' | 'server';
  root_dir: string;
  port: number;
  spa_fallback: boolean;
  visibility: 'private' | 'public';
  created_at: string;
  updated_at: string;
  preview_url: string;
  public_url?: string;
  cloud_sharing_enabled: boolean;
  cloud_plan?: string;
  status: 'ready' | 'missing' | 'running' | 'stopped';
  grants?: SitePeerGrant[];
}

export interface SiteVersion {
  number: number;
  /** What changed, if the publisher said so. */
  note: string;
  file_count: number;
  byte_size: number;
  created_at: string;
}

export interface SiteListResponse {
  sites: Site[];
  cloud_sharing_enabled: boolean;
  cloud_plan?: string;
  public_base_url?: string;
}
