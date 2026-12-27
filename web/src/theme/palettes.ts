/** The colors a generated theme sets. Chart colors stay the same, since they are checked for color blindness. */
export interface GeneratedTokens {
  canvas: string; surface: string; surfaceContainerLow: string; surfaceContainer: string; surfaceContainerHigh: string; surfaceContainerHighest: string;
  onSurface: string; onSurfaceVariant: string;
  primary: string; onPrimary: string; primaryContainer: string; onPrimaryContainer: string;
  accent: string; onAccent: string; accentDot: string;
  secondaryContainer: string; onSecondaryContainer: string;
  tertiary: string; onTertiary: string;
  outline: string; outlineVariant: string; inverseSurface: string; inverseOnSurface: string;
}

/** The styles of Android's wallpaper picker, plus Duo. */
export const STYLES = [
  { id: 'soft', label: 'Soft', group: 'one' },
  { id: 'muted', label: 'Muted', group: 'one' },
  { id: 'vibrant', label: 'Vibrant', group: 'one' },
  { id: 'mono', label: 'Grayscale', group: 'one' },
  { id: 'expressive', label: 'Expressive', group: 'many' },
  { id: 'rainbow', label: 'Rainbow', group: 'many' },
  { id: 'fruit', label: 'Fruit salad', group: 'many' },
  { id: 'duo', label: 'Duo', group: 'many' },
] as const;

export type StyleId = (typeof STYLES)[number]['id'];

// The color maths behind these lives in palettesMath, which is loaded the first time a theme is generated; most
// browsers never use it.

/** The tokens of both schemes for a color. */
export async function generate(source: string, style: StyleId): Promise<Record<'light' | 'dark', GeneratedTokens>> {
  return (await import('./palettesMath')).generate(source, style);
}

/** The color that best stands for a loaded picture, as Android picks one from the wallpaper. */
export async function pictureColor(img: HTMLImageElement): Promise<string> {
  return (await import('./palettesMath')).pictureColor(img);
}

export async function randomColor(): Promise<string> {
  return (await import('./palettesMath')).randomColor();
}
