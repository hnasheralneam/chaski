const RELOAD_KEY = 'chaski-chunk-reload-at';
const RELOAD_WINDOW_MS = 15_000;

const CHUNK_ERROR_PATTERNS = [
  /error loading dynamically imported module/i,
  /failed to fetch dynamically imported module/i,
  /importing a module script failed/i,
  /loading chunk [\w-]+ failed/i,
  /unable to preload css for/i,
];

/** True when a thrown error looks like a missing hashed JS/CSS chunk from an older build. */
export function isChunkLoadError(err: unknown): boolean {
  const msg = err instanceof Error ? err.message : String(err ?? '');
  return CHUNK_ERROR_PATTERNS.some((re) => re.test(msg));
}

/**
 * Reloads the page once when a stale bundle hits a missing chunk after an upgrade.
 * Returns true if a reload was triggered, or false if we already reloaded recently.
 */
export function reloadForNewBuild(
  storage: Pick<Storage, 'getItem' | 'setItem'> | undefined = globalThis.sessionStorage,
  reload: () => void = () => globalThis.location.reload(),
  now: number = Date.now(),
): boolean {
  try {
    const raw = storage?.getItem(RELOAD_KEY);
    const last = raw ? Number(raw) : 0;
    if (Number.isFinite(last) && last > 0 && now - last < RELOAD_WINDOW_MS) {
      return false;
    }
    storage?.setItem(RELOAD_KEY, String(now));
  } catch {
    // If sessionStorage is blocked, avoid an infinite reload loop.
    return false;
  }
  reload();
  return true;
}
