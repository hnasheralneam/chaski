// Graphics run in a sandbox that can load only data: images. The page reads the workspace images that a graphic
// names and puts them into its code, so the model can write short paths and the sandbox stays closed.

const EXT = '\\.(?:png|jpe?g|gif|webp|svg)';
// A quoted path in markup or script, or an unquoted one in CSS url(). Labels are left alone.
const PATH = new RegExp(
  `(?<!\\b(?:alt|title|aria-label)=)(["'\`])([^"'\`<>\\n]{1,500}?${EXT})\\1|(\\burl\\(\\s*)([^"'\`()<>\\s]{1,500}?${EXT})(?=\\s*\\))`,
  'gi',
);
const REMOTE = /^(?:(?!file:)[a-z][a-z0-9+.-]*:|\/\/)/i;

/** The local image paths that a graphic names, each once. */
export function imagePaths(code: string): string[] {
  const found = new Set<string>();
  for (const m of code.matchAll(PATH)) {
    const path = m[2] ?? m[4];
    if (!REMOTE.test(path)) found.add(path);
  }
  return [...found];
}

/** Replaces each path that has a loaded image with the image itself. */
export function embedImages(code: string, images: Map<string, string>): string {
  return code.replace(PATH, (all, quote?: string, quoted?: string, open?: string, bare?: string) => {
    const data = images.get(quoted ?? bare ?? '');
    if (!data) return all;
    return quote ? quote + data + quote : open + data;
  });
}

/** Reads an image as a data: URL. It rejects anything that is not an image. */
export async function loadImage(url: string, signal: AbortSignal): Promise<string> {
  const res = await fetch(url, { signal });
  if (!res.ok) throw new Error(`HTTP ${res.status}`);
  const blob = await res.blob();
  if (!blob.type.startsWith('image/')) throw new Error('not an image');
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => resolve(reader.result as string);
    reader.onerror = () => reject(reader.error);
    reader.readAsDataURL(blob);
  });
}
