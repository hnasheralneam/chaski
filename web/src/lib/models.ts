import type { Endpoint, Settings } from './settings';

/** A model as an endpoint describes it. */
export interface DiscoveredModel {
  id: string;
  /** 0 when the endpoint does not say. */
  context_window: number;
  /** From the public provider list, for endpoints that do not say. */
  listed_context?: number;
  supports_vision?: boolean;
  supports_audio?: boolean;
}

export interface ModelChoices {
  /** Aliases to offer, by display name. */
  models: string[];
  /** Display names by alias. */
  labels: Record<string, string>;
  /** The endpoint behind each alias, once there are several and the display name does not say it. */
  hints: Record<string, string>;
}

/** Names the configured models for pickers. Aliases of one and the same model are offered once. */
export function modelChoices(settings: Settings | undefined, endpoints: Endpoint[]): ModelChoices {
  const all = Object.entries(settings?.models ?? {}).sort(([a], [b]) => (a < b ? -1 : 1));
  const nameOf = (id: string) => endpoints.find((e) => e.id === (id ?? ''))?.name ?? (id || 'Main gateway');
  const homes = new Map<string, Set<string>>();
  for (const [alias, m] of all) homes.set(m.model || alias, (homes.get(m.model || alias) ?? new Set()).add(m.endpoint ?? ''));

  const labels: Record<string, string> = {};
  const hints: Record<string, string> = {};
  const several = new Set(all.map(([, m]) => m.endpoint ?? '')).size > 1;
  const offered = new Map<string, string>();
  for (const [alias, m] of all) {
    const model = m.model || alias;
    const shared = homes.get(model)!.size > 1;
    labels[alias] = shared ? `${model} · ${nameOf(m.endpoint)}` : model;
    if (several && !shared) hints[alias] = nameOf(m.endpoint);
    const key = JSON.stringify([m.endpoint ?? '', model]);
    if (!offered.has(key) || alias === settings?.default_alias) offered.set(key, alias);
  }
  return { models: [...offered.values()].sort((a, b) => labels[a].localeCompare(labels[b])), labels, hints };
}

/** Whether every word of the query appears somewhere in the text. */
export function matchesQuery(query: string, ...text: (string | undefined)[]): boolean {
  const hay = text.filter(Boolean).join(' ').toLowerCase();
  return query.toLowerCase().split(/\s+/).every((word) => hay.includes(word));
}

/** A free alias for a model, from the characters config.yaml accepts. */
export function aliasFor(model: string, endpoint: string, taken: (alias: string) => boolean): string {
  const clean = (s: string) => s.replace(/[^A-Za-z0-9._/-]+/g, '-').replace(/^[^A-Za-z0-9]+/, '');
  const base = clean(model) || 'model';
  if (!taken(base)) return base;
  const full = endpoint ? `${endpoint}/${base}` : base;
  if (!taken(full)) return full;
  for (let n = 2; ; n++) if (!taken(`${full}-${n}`)) return `${full}-${n}`;
}

/** The context size to write down for a model whose endpoint reports none, or a guess would apply; 0 when not needed. */
export const listedContext = (m: DiscoveredModel) => (!m.context_window && (m.listed_context ?? 0) >= 1024 ? m.listed_context! : 0);

/** 131072 → “131K”, 1048576 → “1M”. */
export const contextLabel = (tokens: number) =>
  tokens >= 1e6 ? `${Math.round(tokens / 1e5) / 10}M` : tokens >= 1000 ? `${Math.round(tokens / 1000)}K` : String(tokens);
