import type { ReactNode } from 'react';
import { Box, useMediaQuery } from '@mui/material';
import { m3Tokens, motion, rounded } from '../theme/m3';

/** An M3 “cookie”: a circle whose edge swells into soft lobes. Paths with equal point counts can morph into each other. */
function cookie(lobes: number, depth: number, points = 96): string {
  const at = (i: number) => {
    const a = (i / points) * 2 * Math.PI;
    const r = 48 * (1 - depth + depth * Math.cos(lobes * a));
    return `${(50 + r * Math.sin(a)).toFixed(2)} ${(50 - r * Math.cos(a)).toFixed(2)}`;
  };
  return `M${Array.from({ length: points }, (_, i) => at(i)).join('L')}Z`;
}

const MORPHS = [cookie(8, 0.09), cookie(5, 0.1), cookie(2, 0.14), cookie(4, 0.13), cookie(12, 0.06)];
const LOOP = [...MORPHS, MORPHS[0]].join(';');
const EASE = MORPHS.map(() => '0.38 0 0.22 1').join(';');

/** The expressive loading indicator: one shape that turns while it changes form. */
export function Loader({ size = 48, label }: { size?: number; label?: string }) {
  const still = useMediaQuery('(prefers-reduced-motion: reduce)');
  return (
    <Box
      component="svg" viewBox="0 0 100 100" {...(label ? { role: 'progressbar', 'aria-label': label } : { 'aria-hidden': true })}
      sx={{ display: 'block', width: size, height: size, flexShrink: 0, fill: m3Tokens.tertiary, animation: 'turn 4.5s linear infinite', '@keyframes turn': { to: { transform: 'rotate(360deg)' } } }}
    >
      <path d={MORPHS[0]}>
        {!still && <animate attributeName="d" values={LOOP} dur="3.6s" repeatCount="indefinite" calcMode="spline" keySplines={EASE} />}
      </path>
    </Box>
  );
}

const BADGE = cookie(9, 0.055, 288);

/** The Chaski mark on a slowly turning cookie. */
export function Emblem({ size }: { size: number }) {
  return (
    <Box component="svg" viewBox="0 0 100 100" aria-hidden sx={{ display: 'block', width: size, height: size, flexShrink: 0 }}>
      <Box component="path" d={BADGE} sx={{ fill: m3Tokens.accent, transformOrigin: '50px 50px', animation: 'turn 40s linear infinite', '@keyframes turn': { to: { transform: 'rotate(360deg)' } } }} />
      <path d="M62.6 39.4A17 17 0 1 0 62.6 60.6" fill="none" stroke={m3Tokens.onAccent} strokeWidth="7.5" strokeLinecap="round" />
      <circle cx="67" cy="50" r="4.6" fill={m3Tokens.accentDot} />
    </Box>
  );
}

const TONES = {
  secondary: [m3Tokens.secondaryContainer, m3Tokens.onSecondaryContainer],
  accent: [m3Tokens.accent, m3Tokens.onAccent],
  error: [m3Tokens.errorContainer, m3Tokens.onErrorContainer],
  neutral: [m3Tokens.surfaceContainerHighest, m3Tokens.onSurfaceVariant],
};

export type Tone = keyof typeof TONES;

/** An icon or a short number on a still cookie, for empty states and as the mark of a list item. */
export function ShapeIcon({ size, tone = 'secondary', children }: { size: number; tone?: Tone; children: ReactNode }) {
  const [fill, ink] = TONES[tone];
  return (
    <Box aria-hidden sx={{ position: 'relative', width: size, height: size, flexShrink: 0, display: 'grid', placeItems: 'center', color: ink, fontSize: size * 0.38, fontWeight: 650, lineHeight: 1, ...rounded, '& > *': { position: 'relative' }, '& .MuiSvgIcon-root': { fontSize: size * (size < 64 ? 0.52 : 0.42) } }}>
      <Box component="svg" viewBox="0 0 100 100" sx={{ '&&': { position: 'absolute' }, inset: 0, fill, transition: `fill ${motion.effects}` }}><path d={BADGE} /></Box>
      {typeof children === 'number' ? <span>{children}</span> : children}
    </Box>
  );
}

const WAVE = 12;

/** A wavy progress bar: the used part ripples, the rest is a plain track. */
export function WavyMeter({ percent, width, color }: { percent: number; width: number; color: string }) {
  const end = 3 + (Math.max(4, Math.min(100, percent)) / 100) * (width - 6);
  const points = Array.from({ length: Math.ceil(end - 3) + 1 }, (_, i) => Math.min(3 + i, end));
  const wave = `M${points.map((x) => `${x.toFixed(1)} ${(6 + 2.4 * Math.sin(((x - 3) / WAVE) * 2 * Math.PI)).toFixed(2)}`).join('L')}`;
  return (
    <svg width={width} height={12} aria-hidden style={{ display: 'block', flexShrink: 0 }}>
      {end + 8 < width - 2 && <path d={`M${end + 8} 6H${width - 2}`} stroke={m3Tokens.surfaceContainerHighest} strokeWidth={4} strokeLinecap="round" />}
      <path d={wave} fill="none" stroke={color} strokeWidth={4} strokeLinecap="round" strokeLinejoin="round" />
    </svg>
  );
}
