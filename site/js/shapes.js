/** The app's “cookie”: a circle whose edge swells into soft lobes, in a 100 by 100 box. */
export function cookie(lobes = 9, depth = 0.055, points = 180) {
  let d = 'M';
  for (let i = 0; i < points; i++) {
    const a = (i / points) * 2 * Math.PI;
    const r = 48 * (1 - depth + depth * Math.cos(lobes * a));
    d += `${i ? 'L' : ''}${(50 + r * Math.sin(a)).toFixed(2)} ${(50 - r * Math.cos(a)).toFixed(2)}`;
  }
  return `${d}Z`;
}

/** The Chaski mark on a cookie. */
export const emblem = (fill, turning = true) =>
  `<svg viewBox="0 0 100 100" aria-hidden="true"><path class="${turning ? 'turning' : ''}" d="${cookie()}" fill="${fill}"/><use href="#mark"/></svg>`;

export const still = matchMedia('(prefers-reduced-motion: reduce)').matches;
export const clamp = (n, lo = 0, hi = 1) => Math.min(hi, Math.max(lo, n));
export const lerp = (a, b, t) => a + (b - a) * t;
