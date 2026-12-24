export interface ToolSpec {
  name: string;
  description: string;
  parameters: unknown;
  handler: 'builtin' | 'exec' | 'http';
  command?: string[];
  url?: string;
  timeout_sec?: number;
}

export interface RequestHeader {
  system_prompt: string;
  tools: ToolSpec[];
  header_hash: string;
}

export interface Session {
  id: string;
  title: string;
  model_alias: string;
  workspace_path: string;
  discord_thread_id?: string;
  request_header: RequestHeader;
  last_seq: number;
  status: 'idle' | 'running' | 'compacting';
  archived_at?: string;
  created_at: string;
  updated_at: string;
}

export interface Telemetry {
  prompt_tokens: number;
  cached_tokens: number;
  completion_tokens: number;
  ttft_ms: number;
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
  queue?: QueuedMessage[];
  data?: any;
}
