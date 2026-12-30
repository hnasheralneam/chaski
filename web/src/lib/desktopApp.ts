/** The Chaski app that connects a computer. Every release has these files under the same names. */
const RELEASE = 'https://github.com/hnasheralneam/chaski/releases/latest/download/';

export type AppSystem = 'windows' | 'mac' | 'linux';

export interface AppDownload { system: AppSystem; label: string; href: string }

export const APP_DOWNLOADS: AppDownload[] = [
  { system: 'windows', label: 'Windows', href: RELEASE + 'Chaski-Setup.exe' },
  { system: 'mac', label: 'macOS', href: RELEASE + 'Chaski.dmg' },
  { system: 'linux', label: 'Ubuntu and Debian (.deb)', href: RELEASE + 'Chaski-linux-amd64.deb' },
  { system: 'linux', label: 'Fedora and openSUSE (.rpm)', href: RELEASE + 'Chaski-linux-amd64.rpm' },
  { system: 'linux', label: 'Ubuntu and Debian on ARM (.deb)', href: RELEASE + 'Chaski-linux-arm64.deb' },
  { system: 'linux', label: 'Fedora and openSUSE on ARM (.rpm)', href: RELEASE + 'Chaski-linux-arm64.rpm' },
];

/** What to do about the warnings that systems show until the installers are signed. */
export const OPENING_HINT: Record<AppSystem, string> = {
  windows: 'If Windows says it protected your PC, choose More info, then Run anyway.',
  mac: 'Drag Chaski to Applications and open it. If macOS blocks it, open System Settings, choose Privacy & Security, scroll down, and click Open Anyway.',
  linux: 'Open the file with your software installer. Chaski then appears among your apps.',
};

/** The system the app can run on, or null on phones and tablets. An iPad says it is a Mac, but has a touch screen. */
export function appSystem(userAgent: string, touchPoints = 0): AppSystem | null {
  if (/Android|iPhone|iPad|iPod|Mobile|CrOS/i.test(userAgent)) return null;
  if (/Windows/.test(userAgent)) return 'windows';
  if (/Macintosh|Mac OS X/.test(userAgent)) return touchPoints > 1 ? null : 'mac';
  return /Linux|X11/.test(userAgent) ? 'linux' : null;
}

/** Chaski Cloud does not accept computers yet. */
export function acceptsComputers(hostname: string): boolean {
  return hostname !== 'mychaski.dev' && !hostname.endsWith('.mychaski.dev');
}

/** The app only sends its token over HTTPS, or to its own computer. */
export function reachableByApp(protocol: string, hostname: string): boolean {
  return protocol === 'https:' || hostname === 'localhost' || hostname === '[::1]' || /^127(\.\d+){3}$/.test(hostname);
}

/** The token in the address the app opens Chaski with, "#sign-in=<token>", or "". */
export function signInToken(hash: string): string {
  const value = /^#sign-in=(.+)$/.exec(hash)?.[1];
  return value ? new URLSearchParams('t=' + value).get('t') ?? '' : '';
}

/** Deep link that opens the installed Chaski desktop app with a one-time pairing code. */
export function chaskiPairUrl(origin: string, code: string): string {
  return `chaski://pair?server=${encodeURIComponent(origin)}&code=${encodeURIComponent(code)}`;
}
