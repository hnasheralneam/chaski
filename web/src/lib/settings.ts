export interface ApprovalRule {
  action: 'allow' | 'ask' | 'deny';
  tool: string;
  pattern: string;
  reason: string;
}

/** A service that serves models. Its key stays on the server. */
export interface Endpoint {
  /** Empty for the gateway set in config.yaml. */
  id: string;
  name: string;
  base_url: string;
  /** ID in the public provider list, if it came from there. */
  provider: string;
  key_set: boolean;
}

/** Context sizes the endpoints report, by endpoint ID and model name. */
export type Limits = Record<string, Record<string, number>>;

export type ThemeMode = 'system' | 'light' | 'dark';

export interface ServerAppearance {
  mode?: ThemeMode;
  color?: string;
  style?: string;
  backdrop?: 'off' | 'bing' | 'nasa' | 'any';
  daily?: boolean;
  picture_color?: string;
  hidden?: string[];
}

export interface Settings {
  default_alias: string;
  models: Record<string, { /** Empty for the main gateway. */ endpoint: string; model: string; /** 0 uses the limit the endpoint reports. */ context_window: number; text_only: boolean }>;
  /** Aliases to try, in order, when a session's model fails. */
  fallbacks: string[];
  coding_agent_model_alias: string;
  claude_code_gateway: boolean;
  codex_gateway: boolean;
  auto_title_mode: 'start' | 'completion' | 'off';
  max_steps: number;
  /** What a turn does every max_steps steps. */
  step_check: 'off' | 'remind' | 'pause';
  /** Go on past a pause at max_steps while the plan has unfinished items. */
  auto_continue: boolean;
  max_subagents: number;
  compaction_threshold: number;
  /** Share of the context the newest messages may take after compaction. */
  keep_recent: number;
  prune_min_bytes: number;
  searxng_url: string;
  firecrawl_url: string;
  approvals: ApprovalRule[];
  auto_memory: boolean;
  /** Enable Sites (publish, preview, and share web apps). */
  sites_enabled: boolean;
  /** Continue sessions whose last turn was stopped by a restart. */
  auto_resume: boolean;
  show_thinking: boolean;
  appearance?: ServerAppearance;
}

export interface TeamUsageLimit {
  enabled: boolean;
  daily_limit: number;
  monthly_limit: number;
  daily_used: number;
  monthly_used: number;
}

export interface TeamStatus {
  chat_url?: string;
  spaces?: { slug: string; name: string }[];
  username: string;
  display_name?: string;
  is_admin?: boolean;
  roles?: string[];
  console_url?: string;
  byok_allowed?: boolean;
  usage_limit?: TeamUsageLimit;
  update_available?: boolean;
}

export interface DiscordStatus {
  enabled: boolean;
  token_set: boolean;
  channel_id: string;
  connected: boolean;
  bot_username?: string;
  error?: string;
}

export interface SystemInfo {
  listen_addr: string;
  loopback: boolean;
  auth_required: boolean;
  gateway_url: string;
  gateway_key_set: boolean;
  workspace_path: string;
  config_dir: string;
  discord_enabled: boolean;
  discord_token_set?: boolean;
  discord_channel_id?: string;
  managed?: boolean;
  enterprise_url?: string;
  relay_url?: string;
  team?: TeamStatus;
  installed_harnesses?: string[];
  unavailable_tools: Record<string, string>;
  /** Why no chat can start: there is no usable default model. */
  model_problem?: string;
}

export interface SettingsResponse {
  settings: Settings;
  system: SystemInfo;
  endpoints: Endpoint[];
  context_limits: Limits | null;
  /** Reasoning efforts of models known to accept only some, by alias. */
  effort_levels: Record<string, string[]>;
}

export interface ModelRow {
  key: number;
  endpoint: string;
  alias: string;
  model: string;
  contextWindow: string;
  textOnly: boolean;
}

/** Number fields stay text while editing, so they can be cleared and retyped. */
export interface Draft {
  models: ModelRow[];
  defaultAlias: string;
  fallbacks: string[];
  codingAlias: string;
  claudeGateway: boolean;
  codexGateway: boolean;
  titles: Settings['auto_title_mode'];
  maxSteps: string;
  stepCheck: Settings['step_check'];
  autoContinue: boolean;
  maxSubagents: string;
  thresholdPct: string;
  keepPct: string;
  pruneBytes: string;
  searxng: string;
  firecrawl: string;
  approvals: ApprovalRule[];
  autoMemory: boolean;
  sitesEnabled: boolean;
  autoResume: boolean;
  showThinking: boolean;
}

export const toDraft = (s: Settings): Draft => ({
  models: Object.entries(s.models).sort(([a], [b]) => a.localeCompare(b)).map(([alias, m], key) => ({ key, endpoint: m.endpoint, alias, model: m.model, contextWindow: m.context_window ? String(m.context_window) : '', textOnly: m.text_only })),
  defaultAlias: s.default_alias,
  fallbacks: s.fallbacks ?? [],
  claudeGateway: s.claude_code_gateway,
  codexGateway: s.codex_gateway,
  codingAlias: s.coding_agent_model_alias,
  titles: s.auto_title_mode,
  maxSteps: String(s.max_steps),
  stepCheck: s.step_check,
  autoContinue: s.auto_continue,
  maxSubagents: String(s.max_subagents),
  thresholdPct: String(Math.round(s.compaction_threshold * 1000) / 10),
  keepPct: String(Math.round(s.keep_recent * 1000) / 10),
  pruneBytes: String(s.prune_min_bytes),
  searxng: s.searxng_url,
  firecrawl: s.firecrawl_url,
  approvals: s.approvals,
  autoMemory: s.auto_memory,
  sitesEnabled: s.sites_enabled ?? true,
  autoResume: s.auto_resume,
  showThinking: s.show_thinking,
});

/** Takes over settings changed elsewhere, keeping the fields edited here since they were last saved. */
export function rebase(draft: Draft, saved: Draft, next: Draft): Draft {
  const edited = (Object.keys(draft) as (keyof Draft)[]).filter((k) => JSON.stringify(draft[k]) !== JSON.stringify(saved[k]));
  return { ...next, ...Object.fromEntries(edited.map((k) => [k, draft[k]])) };
}

export function toSettings(d: Draft): Settings {
  const whole = (label: string, text: string) => {
    if (!/^\d+$/.test(text.trim())) throw new Error(`${label} must be a whole number`);
    return Number(text);
  };
  const models: Settings['models'] = {};
  for (const r of d.models) {
    const alias = r.alias.trim();
    if (!alias) throw new Error('Every model needs an alias');
    if (Object.hasOwn(models, alias)) throw new Error(`The alias “${alias}” is used twice`);
    models[alias] = { endpoint: r.endpoint, model: r.model.trim(), context_window: r.contextWindow.trim() ? whole(`Context for “${alias}”`, r.contextWindow) : 0, text_only: r.textOnly };
  }
  const share = (label: string, text: string) => {
    const pct = Number(text);
    if (!text.trim() || !Number.isFinite(pct)) throw new Error(`${label} must be a number`);
    return pct / 100;
  };
  return {
    models,
    default_alias: d.defaultAlias.trim(),
    fallbacks: d.fallbacks.map((a) => a.trim()).filter((a) => Object.hasOwn(models, a)),
    claude_code_gateway: d.claudeGateway,
    codex_gateway: d.codexGateway,
    coding_agent_model_alias: d.codingAlias.trim(),
    auto_title_mode: d.titles,
    max_steps: whole('Steps', d.maxSteps),
    step_check: d.stepCheck,
    auto_continue: d.autoContinue,
    max_subagents: whole('Subagents at the same time', d.maxSubagents),
    compaction_threshold: share('The compaction threshold', d.thresholdPct),
    keep_recent: share('Recent messages to keep', d.keepPct),
    prune_min_bytes: whole('Shorten tool results over', d.pruneBytes),
    searxng_url: d.searxng.trim(),
    firecrawl_url: d.firecrawl.trim(),
    approvals: d.approvals.map((r) => ({ ...r, tool: r.tool.trim() })),
    auto_memory: d.autoMemory,
    sites_enabled: d.sitesEnabled,
    auto_resume: d.autoResume,
    show_thinking: d.showThinking,
  };
}

/** Settings sections in the order they appear on the Settings page. */
export const SETTINGS_SECTIONS = [
  'Updates',
  'Appearance',
  'Models',
  'Sessions',
  'Notifications',
  'Discord',
  'Permissions',
  'Credentials',
  'Compaction',
  'Web access',
  'Backup',
  'System',
  'Server stats',
  'Server problems',
] as const;

export type SettingsSectionTitle = (typeof SETTINGS_SECTIONS)[number];

/** Extra keywords used to match each settings section in both page search and global search. */
export const SETTINGS_SECTION_KEYWORDS: Record<SettingsSectionTitle, string> = {
  Updates: 'installed version release git main automatic patches pin upgrade check for updates',
  Appearance: 'theme dark light system color shades accent chaski start page picture backdrop bing nasa daily sidebar hide plugins',
  Models: 'endpoints providers api key base url default model coding agent fallback chain context tokens alias text only vision claude code codex gateway retry',
  Sessions: 'name sessions automatically title during long runs step limit remind pause max steps subagents keep going auto continue restart resume plan thinking thought memory remember lasting facts wiki user',
  Notifications: 'play sound approval notify browser alert',
  Discord: 'bot token channel id thread slash commands approval buttons connect disconnect',
  Permissions: 'approval rules allow ask deny tool matches regular expression regex reason full access',
  Credentials: 'logins commands secrets password api key token server',
  Compaction: 'summarize summary context limit start at threshold recent messages keep shorten tool results bytes prune',
  'Web access': 'searxng duckduckgo web_search firecrawl web_read address url',
  Backup: 'export import zip download restore move transfer another machine computer',
  System: 'address listen loopback network access token auth model gateway discord workspace config folder sign out logout managed enterprise console unavailable tools read-only desktop app download connect computer',
  'Server stats': 'ram memory cpu load disk storage swap uptime process heap rss goroutines gc hostname os arch go version usage health monitor',
  'Server problems': 'errors log logs recent crash restart investigate',
};

/** Filters settings section titles by matching every whitespace-separated term against the section title and its searchable text. */
export function filterSettingsSections<T extends string>(
  sections: readonly T[],
  query: string,
  textBySection: Partial<Record<T, string>>,
): T[] {
  const terms = query.trim().toLowerCase().split(/\s+/).filter(Boolean);
  if (terms.length === 0) return [...sections];
  return sections.filter((section) => {
    const haystack = `${section} ${textBySection[section] ?? ''}`.toLowerCase();
    return terms.every((term) => haystack.includes(term));
  });
}
