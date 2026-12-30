import { useEffect, useState, useSyncExternalStore } from 'react';
import { generate, STYLES, type StyleId } from './palettes';
import { chaski, type Scheme, type Tokens } from './m3';
import type { ServerAppearance, ThemeMode } from '../lib/settings';

export type BackdropSource = 'off' | 'bing' | 'nasa' | 'any';

export interface Picture { id: string; title: string; credit: string; link: string }

export interface Appearance {
  /** 'system', 'light', or 'dark'; undefined until chosen or received from the server. */
  mode?: ThemeMode;
  /** 'chaski' for the built-in colors, 'system' to follow the system's accent color, 'picture' to follow the start page picture, or a hex color. */
  color: string;
  style: StyleId;
  backdrop: BackdropSource;
  /** Whether a picture stays for the day or changes with every new session. */
  daily: boolean;
  /** The last picture's main color, so its theme is there before the picture is. */
  pictureColor: string;
  /** Navigation items left out of the sidebar: view names, and 'plugin:<id>' for plugin pages. */
  hidden: string[];
}

const KEY = 'chaski-appearance';
const HEX = /^#[0-9a-f]{6}$/i;
/** The built-in marigold: what a style starts from until a color is chosen. */
export const BASE_COLOR = '#F0BF5A';
const DEFAULTS: Appearance = { color: 'chaski', style: 'soft', backdrop: 'off', daily: false, pictureColor: BASE_COLOR, hidden: ['usage'] };

function normalize(raw: Partial<Appearance & { picture_color?: string }>): Appearance {
  const a: Appearance = {
    ...DEFAULTS,
    ...raw,
    ...(raw.picture_color && !raw.pictureColor ? { pictureColor: raw.picture_color } : {}),
  };
  if (a.mode !== undefined && !['system', 'light', 'dark'].includes(a.mode)) delete a.mode;
  if (!['chaski', 'system', 'picture'].includes(a.color) && !HEX.test(a.color)) a.color = DEFAULTS.color;
  if (!STYLES.some((s) => s.id === a.style)) a.style = DEFAULTS.style;
  if (!['off', 'bing', 'nasa', 'any'].includes(a.backdrop)) a.backdrop = DEFAULTS.backdrop;
  a.daily = Boolean(a.daily);
  if (!HEX.test(a.pictureColor)) a.pictureColor = DEFAULTS.pictureColor;
  a.hidden = Array.isArray(a.hidden) ? a.hidden.filter((h) => typeof h === 'string') : DEFAULTS.hidden;
  return a;
}

function read(): Appearance {
  try {
    return normalize(JSON.parse(localStorage.getItem(KEY) ?? '{}'));
  } catch {
    return DEFAULTS;
  }
}

export function toServerAppearance(a: Appearance): ServerAppearance {
  return {
    ...(a.mode && { mode: a.mode }),
    color: a.color,
    style: a.style,
    backdrop: a.backdrop,
    daily: a.daily,
    picture_color: a.pictureColor,
    hidden: a.hidden,
  };
}

function appearanceEqual(a: Appearance, b: Appearance): boolean {
  return a.mode === b.mode &&
    a.color === b.color &&
    a.style === b.style &&
    a.backdrop === b.backdrop &&
    a.daily === b.daily &&
    a.pictureColor === b.pictureColor &&
    a.hidden.length === b.hidden.length &&
    a.hidden.every((v, i) => v === b.hidden[i]);
}

let current = read();
let saver: ((next: Appearance) => void) | null = null;
const listeners = new Set<() => void>();
const subscribe = (l: () => void) => { listeners.add(l); return () => { listeners.delete(l); }; };
const publish = (next: Appearance) => { current = next; listeners.forEach((l) => l()); };

export function setAppearanceSaver(fn: ((next: Appearance) => void) | null) {
  saver = fn;
}

/** Applies appearance synced from the server without writing it back. */
export function applyServerAppearance(server: ServerAppearance | undefined) {
  if (!server) return;
  const next = normalize({
    mode: server.mode,
    color: server.color,
    style: server.style as StyleId | undefined,
    backdrop: server.backdrop,
    daily: server.daily,
    picture_color: server.picture_color,
    hidden: server.hidden,
  });
  if (appearanceEqual(current, next)) return;
  try { localStorage.setItem(KEY, JSON.stringify(next)); } catch { /* applies until the page closes */ }
  publish(next);
}

/** The accent color the browser reports, or null when it does not support that. */
function readSystemColor(): string | null {
  if (!CSS.supports('color', 'AccentColor')) return null;
  const probe = document.createElement('span');
  // A fixed scheme keeps the color from changing between light and dark.
  probe.style.cssText = 'display:none;color-scheme:light;color:AccentColor';
  document.documentElement.append(probe);
  const rgb = /^rgba?\((\d+), (\d+), (\d+)/.exec(getComputedStyle(probe).color);
  probe.remove();
  return rgb && `#${rgb.slice(1).map((n) => Number(n).toString(16).padStart(2, '0')).join('')}`;
}

let systemColor = readSystemColor();
export const useSystemColor = () => useSyncExternalStore(subscribe, () => systemColor);

// Browsers do not announce a new accent color, so look again when the user comes back from changing it.
window.addEventListener('focus', () => {
  const next = readSystemColor();
  if (next === systemColor) return;
  systemColor = next;
  publish({ ...current });
});

// Other open tabs follow along.
window.addEventListener('storage', (e) => { if (e.key === KEY) publish(read()); });

export function setAppearance(change: Partial<Appearance>, persist = true) {
  const next = normalize({ ...current, ...change });
  try { localStorage.setItem(KEY, JSON.stringify(next)); } catch { /* applies until the page closes */ }
  publish(next);
  if (persist && saver) saver(next);
}

export const useAppearance = () => useSyncExternalStore(subscribe, () => current);

/** The color a theme is generated from, or null for the built-in one. */
export function sourceColor(a: Appearance): string | null {
  switch (a.color) {
    case 'chaski': return null;
    case 'system': return systemColor;
    case 'picture': return a.pictureColor;
    default: return a.color;
  }
}

/** Literal colors of both schemes, for places CSS variables cannot reach. The built-in colors are used until a
 *  generated theme is ready, since generating one loads the color maths on first use. */
export function useColors(): Record<Scheme, Tokens> {
  const a = useAppearance();
  const source = sourceColor(a);
  const key = source ? `${source}|${a.style}` : '';
  const [made, setMade] = useState<{ key: string; colors: Record<Scheme, Tokens> } | null>(null);
  useEffect(() => {
    if (!source) return;
    let live = true;
    void generate(source, a.style).then((g) => {
      if (live) setMade({ key, colors: { light: { ...chaski.light, ...g.light }, dark: { ...chaski.dark, ...g.dark } } });
    }).catch(() => { /* stays on the built-in colors */ });
    return () => { live = false; };
  }, [key]);
  return made?.key === key ? made.colors : chaski;
}
