/// <reference types="vite/client" />
import sansURL from '@fontsource-variable/google-sans-flex/files/google-sans-flex-latin-rond-normal.woff2?url';
import codeURL from '@fontsource-variable/google-sans-code/files/google-sans-code-latin-wght-normal.woff2?url';

async function face(family: string, url: string): Promise<string> {
  const response = await fetch(url);
  if (!response.ok) throw new Error(`font: ${response.status}`);
  const data = await response.blob();
  const address = await new Promise<string>((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => resolve(String(reader.result).replace(/^data:[^;,]*/, 'data:font/woff2'));
    reader.onerror = () => reject(reader.error ?? new Error('font'));
    reader.readAsDataURL(data);
  });
  return `@font-face{font-family:"${family}";font-weight:1 1000;src:url(${address}) format("woff2");}`;
}

let loaded: Promise<string> | undefined;

/** The app's fonts as CSS for plugin pages, which can load nothing themselves. Without them a page uses the system's. */
export function pluginFonts(): Promise<string> {
  loaded ??= Promise.all([face('Google Sans Flex', sansURL), face('Google Sans Code', codeURL)])
    .then((faces) => faces.join('\n'))
    .catch(() => { loaded = undefined; return ''; });
  return loaded;
}
