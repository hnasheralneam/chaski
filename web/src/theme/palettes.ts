import {
  Hct, QuantizerCelebi, SchemeExpressive, SchemeFruitSalad, SchemeMonochrome, SchemeNeutral, SchemeRainbow, SchemeTonalSpot, SchemeVibrant, Score, TonalPalette,
  argbFromHex, argbFromRgb, hexFromArgb, type DynamicScheme,
} from '@material/material-color-utilities';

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

interface Palettes { primary: TonalPalette; secondary: TonalPalette; tertiary: TonalPalette; neutral: TonalPalette; variant: TonalPalette }

const from = (s: DynamicScheme): Palettes => ({ primary: s.primaryPalette, secondary: s.secondaryPalette, tertiary: s.tertiaryPalette, neutral: s.neutralPalette, variant: s.neutralVariantPalette });

/** Android turns the third color toward another hue; here every role keeps the chosen one. */
const oneHue = (p: Palettes): Palettes => {
  const { hue, chroma } = p.primary;
  const keep = (c: number) => TonalPalette.fromHueAndChroma(hue, c);
  return { primary: p.primary, secondary: keep(p.secondary.chroma), tertiary: keep(Math.min(chroma, 48)), neutral: keep(p.neutral.chroma), variant: keep(p.variant.chroma) };
};

const duo = (c: Hct): Palettes => {
  const other = (c.hue + 180) % 360;
  return {
    primary: TonalPalette.fromHueAndChroma(c.hue, Math.max(56, c.chroma)), secondary: TonalPalette.fromHueAndChroma(other, 32), tertiary: TonalPalette.fromHueAndChroma(other, 48),
    neutral: TonalPalette.fromHueAndChroma(other, 6), variant: TonalPalette.fromHueAndChroma(other, 9),
  };
};

/** The styles of Android's wallpaper picker, plus Duo. */
export const STYLES = [
  { id: 'soft', label: 'Soft', group: 'one', make: (c: Hct) => oneHue(from(new SchemeTonalSpot(c, false, 0))) },
  { id: 'muted', label: 'Muted', group: 'one', make: (c: Hct) => oneHue(from(new SchemeNeutral(c, false, 0))) },
  { id: 'vibrant', label: 'Vibrant', group: 'one', make: (c: Hct) => oneHue(from(new SchemeVibrant(c, false, 0))) },
  { id: 'mono', label: 'Grayscale', group: 'one', make: (c: Hct) => from(new SchemeMonochrome(c, false, 0)) },
  { id: 'expressive', label: 'Expressive', group: 'many', make: (c: Hct) => from(new SchemeExpressive(c, false, 0)) },
  { id: 'rainbow', label: 'Rainbow', group: 'many', make: (c: Hct) => from(new SchemeRainbow(c, false, 0)) },
  { id: 'fruit', label: 'Fruit salad', group: 'many', make: (c: Hct) => from(new SchemeFruitSalad(c, false, 0)) },
  { id: 'duo', label: 'Duo', group: 'many', make: duo },
] as const;

export type StyleId = (typeof STYLES)[number]['id'];

/** The most colorful tone that still carries dark text. */
function accentTone(p: TonalPalette): number {
  const tones = Array.from({ length: 23 }, (_, i) => 84 - i);
  const chroma = tones.map((t) => p.getHct(t).chroma);
  return tones[chroma.findIndex((c) => c >= Math.max(...chroma) * 0.95)];
}

export function generate(source: string, style: StyleId): Record<'light' | 'dark', GeneratedTokens> {
  const p = STYLES.find((s) => s.id === style)!.make(Hct.fromInt(argbFromHex(source)));
  const of = (palette: TonalPalette) => (tone: number) => hexFromArgb(palette.tone(tone));
  const [primary, secondary, tertiary, neutral, variant] = [p.primary, p.secondary, p.tertiary, p.neutral, p.variant].map(of);
  const accents = { accent: primary(accentTone(p.primary)), onAccent: primary(10), accentDot: tertiary(30) };
  return {
    light: {
      canvas: variant(92), surface: neutral(99), surfaceContainerLow: neutral(96), surfaceContainer: neutral(94), surfaceContainerHigh: neutral(91), surfaceContainerHighest: variant(87),
      onSurface: neutral(10), onSurfaceVariant: variant(30),
      primary: primary(38), onPrimary: primary(100), primaryContainer: primary(90), onPrimaryContainer: primary(20), ...accents,
      secondaryContainer: secondary(89), onSecondaryContainer: secondary(20), tertiary: tertiary(38), onTertiary: tertiary(100),
      outline: variant(50), outlineVariant: variant(84), inverseSurface: neutral(20), inverseOnSurface: neutral(95),
    },
    dark: {
      canvas: neutral(4), surface: neutral(8), surfaceContainerLow: neutral(12), surfaceContainer: neutral(15), surfaceContainerHigh: neutral(19), surfaceContainerHighest: variant(25),
      onSurface: neutral(90), onSurfaceVariant: variant(80),
      primary: primary(80), onPrimary: primary(20), primaryContainer: primary(30), onPrimaryContainer: primary(90), ...accents,
      secondaryContainer: secondary(30), onSecondaryContainer: secondary(90), tertiary: tertiary(80), onTertiary: tertiary(20),
      outline: variant(60), outlineVariant: variant(30), inverseSurface: neutral(90), inverseOnSurface: neutral(20),
    },
  };
}

/** The color that best stands for a loaded picture, as Android picks one from the wallpaper. */
export function pictureColor(img: HTMLImageElement): string {
  const canvas = document.createElement('canvas');
  const scale = 112 / Math.max(img.naturalWidth, img.naturalHeight);
  canvas.width = Math.max(1, Math.round(img.naturalWidth * scale));
  canvas.height = Math.max(1, Math.round(img.naturalHeight * scale));
  const ctx = canvas.getContext('2d')!;
  ctx.drawImage(img, 0, 0, canvas.width, canvas.height);
  const { data } = ctx.getImageData(0, 0, canvas.width, canvas.height);
  const pixels: number[] = [];
  for (let i = 0; i < data.length; i += 4) pixels.push(argbFromRgb(data[i], data[i + 1], data[i + 2]));
  return hexFromArgb(Score.score(QuantizerCelebi.quantize(pixels, 128))[0]);
}

export const randomColor = () => hexFromArgb(Hct.from(Math.random() * 360, 48 + Math.random() * 40, 45 + Math.random() * 30).toInt());
