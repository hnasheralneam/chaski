// Draws a slide as elements, at 1 px for each point. It covers what slides mostly hold: text with its inherited format,
// shapes, pictures, tables, and common charts. What it cannot draw it names in missing.
import { EMU, boxOf, inherited, placeholder, readChart, readXfrm, related, shapeTree, slidePaths, slideSize } from '../cli/deck.mjs';
import { els, kid, kids, text } from '../cli/zip.mjs';
import { drawChart } from './chart.js';
import { h } from './dom.js';

const NS = 'http://www.w3.org/2000/svg';
export function svg(tag, attrs = {}, ...children) {
  const el = document.createElementNS(NS, tag);
  for (const [k, v] of Object.entries(attrs)) if (v != null) el.setAttribute(k, v);
  el.append(...children.filter(Boolean));
  return el;
}

const attr = (el, name) => el?.getAttribute(name) || undefined;
const num = (el, name, or = 0) => { const v = Number(attr(el, name) ?? NaN); return Number.isFinite(v) ? v : or; };
const PICTURES = { png: 'image/png', jpg: 'image/jpeg', jpeg: 'image/jpeg', gif: 'image/gif', bmp: 'image/bmp', webp: 'image/webp', svg: 'image/svg+xml' };
const NAMED = { black: '000000', white: 'FFFFFF', red: 'FF0000', green: '008000', blue: '0000FF', yellow: 'FFFF00', gray: '808080', grey: '808080', orange: 'FFA500' };

// ---- Colors ----

function toHsl([r, g, b]) {
  const max = Math.max(r, g, b), min = Math.min(r, g, b), l = (max + min) / 2, d = max - min;
  if (!d) return [0, 0, l];
  const s = d / (l > 0.5 ? 2 - max - min : max + min);
  return [(max === r ? (g - b) / d + (g < b ? 6 : 0) : max === g ? (b - r) / d + 2 : (r - g) / d + 4) / 6, s, l];
}
function fromHsl([hue, s, l]) {
  const f = (n) => { const k = (n + hue * 12) % 12; return l - s * Math.min(l, 1 - l) * Math.max(-1, Math.min(k - 3, 9 - k, 1)); };
  return [f(0), f(8), f(4)];
}

// Shades and tints are mixed in linear light.
const flat = (x) => (x <= 0.04045 ? x / 12.92 : ((x + 0.055) / 1.055) ** 2.4);
const curve = (x) => (x <= 0.0031308 ? x * 12.92 : 1.055 * x ** (1 / 2.4) - 0.055);

/** The color that a node such as solidFill names. phClr is the color that a style is used with. */
function color(node, cx, phClr) {
  const c = node && kids(node).find((k) => k.localName.endsWith('Clr'));
  if (!c) return undefined;
  const value = attr(c, 'val');
  let hex;
  if (c.localName === 'schemeClr') { if (value === 'phClr') { if (!phClr) return undefined; hex = phClr; } else hex = cx.theme.colors[cx.map[value] ?? value]; }
  else if (c.localName === 'sysClr') hex = attr(c, 'lastClr') ?? (value === 'window' ? 'FFFFFF' : '000000');
  else if (c.localName === 'prstClr') hex = NAMED[value];
  else if (c.localName === 'srgbClr') hex = value;
  if (!/^[0-9a-f]{6}/i.test(hex ?? '')) return undefined;
  let rgb = [0, 2, 4].map((i) => parseInt(hex.slice(i, i + 2), 16) / 255), alpha = hex.length === 8 ? parseInt(hex.slice(6), 16) / 255 : 1;
  for (const m of kids(c)) {
    const v = num(m, 'val') / 100000;
    if (m.localName === 'alpha') alpha *= v;
    else if (m.localName === 'shade') rgb = rgb.map((x) => curve(flat(x) * v));
    else if (m.localName === 'tint') rgb = rgb.map((x) => curve(flat(x) * v + 1 - v));
    else if (['lumMod', 'lumOff', 'satMod', 'satOff'].includes(m.localName)) {
      const hsl = toHsl(rgb), i = m.localName.startsWith('lum') ? 2 : 1;
      hsl[i] = Math.min(1, Math.max(0, m.localName.endsWith('Mod') ? hsl[i] * v : hsl[i] + v));
      rgb = fromHsl(hsl);
    }
  }
  const out = rgb.map((x) => Math.round(Math.min(1, Math.max(0, x)) * 255).toString(16).padStart(2, '0')).join('');
  return `#${out}${alpha < 1 ? Math.round(alpha * 255).toString(16).padStart(2, '0') : ''}`;
}

function readTheme(zip, path) {
  const theme = { colors: {}, fonts: {}, fills: [], backs: [], lines: [] };
  if (!path) return theme;
  const doc = zip.xml(path), scheme = els(doc, 'clrScheme')[0];
  for (const c of scheme ? kids(scheme) : []) theme.colors[c.localName] = attr(kids(c)[0], 'lastClr') ?? attr(kids(c)[0], 'val');
  for (const [key, name] of [['mj', 'majorFont'], ['mn', 'minorFont']]) theme.fonts[key] = attr(els(doc, name)[0] && kid(els(doc, name)[0], 'latin'), 'typeface');
  const list = (name) => { const l = els(doc, name)[0]; return l ? kids(l) : []; };
  return { ...theme, fills: list('fillStyleLst'), backs: list('bgFillStyleLst'), lines: list('lnStyleLst') };
}

// ---- Fills ----

const FILLS = ['solidFill', 'gradFill', 'blipFill', 'pattFill', 'noFill', 'grpFill'];
const fillOf = (node) => node && kids(node).find((k) => FILLS.includes(k.localName));

function picture(cx, blip, part) {
  const id = attr(blip, 'r:embed'), path = id && cx.zip.rels(part).get(id)?.path, type = PICTURES[path?.split('.').pop().toLowerCase()];
  if (!type || !cx.zip.has(path)) { cx.missing.add('some pictures'); return undefined; }
  if (!cx.urls.has(path)) cx.urls.set(path, URL.createObjectURL(new Blob([cx.zip.parts[path]], { type })));
  return cx.urls.get(path);
}

/** A fill as CSS, and as one plain color for SVG. */
function paint(fill, cx, part, phClr) {
  switch (fill?.localName) {
    case 'solidFill': { const c = color(fill, cx, phClr); return c && { css: c, flat: c }; }
    case 'pattFill': { const c = color(kid(fill, 'bgClr'), cx, phClr); return c && { css: c, flat: c }; }
    case 'grpFill': return cx.group;
    case 'gradFill': {
      const stops = els(fill, 'gs').map((g) => ({ at: num(g, 'pos') / 1000, c: color(g, cx, phClr) })).filter((s) => s.c).sort((a, b) => a.at - b.at);
      if (!stops.length) return undefined;
      const lin = kid(fill, 'lin'), list = stops.map((s) => `${s.c} ${s.at}%`).join(', ');
      return { css: lin || !kid(fill, 'path') ? `linear-gradient(${num(lin, 'ang') / 60000 + 90}deg, ${list})` : `radial-gradient(${list})`, flat: stops[0].c, stops, angle: num(lin, 'ang') / 60000 };
    }
    case 'blipFill': { const url = picture(cx, kid(fill, 'blip'), part); return url && { css: `url("${url}") center / 100% 100% no-repeat`, url }; }
    default: return undefined;
  }
}

function shapeFill(shape, cx, part) {
  const own = fillOf(kid(shape, 'spPr'));
  if (own) return paint(own, cx, part);
  const ref = kid(kid(shape, 'style') ?? shape, 'fillRef'), idx = num(ref, 'idx');
  return idx ? paint(cx.theme.fills[idx - 1], cx, part, color(ref, cx)?.slice(1)) ?? undefined : undefined;
}

function shapeLine(shape, cx, node = kid(shape, 'spPr')) {
  const ln = node && kid(node, 'ln'), ref = kid(kid(shape, 'style') ?? shape, 'lnRef'), base = cx.theme.lines[num(ref, 'idx') - 1];
  const fill = fillOf(ln);
  if (fill?.localName === 'noFill' || (!fill && !base)) return undefined;
  const c = fill ? paint(fill, cx)?.flat : color(ref, cx);
  const dash = attr(ln && kid(ln, 'prstDash'), 'val');
  const width = Math.max(0.5, (num(ln, 'w') || num(base, 'w') || 9525) / EMU);
  return c && { color: c, width, dash: dash && dash !== 'solid' ? (/dot/i.test(dash) && !/dash/i.test(dash) ? [width, width * 2] : [width * 4, width * 3]).join(' ') : undefined, head: arrow(ln, 'headEnd'), tail: arrow(ln, 'tailEnd') };
}
const arrow = (ln, name) => { const t = attr(ln && kid(ln, name), 'type'); return Boolean(t && t !== 'none'); };

// ---- Shapes ----

const star = (n, inner) => (w, t) => Array.from({ length: n * 2 }, (_, i) => { const a = (i * Math.PI) / n - Math.PI / 2, r = i % 2 ? inner : 1; return [w / 2 + (w / 2) * r * Math.cos(a), t / 2 + (t / 2) * r * Math.sin(a)]; });
const POLYGONS = {
  triangle: (w, t, a) => [[w * a(0, 0.5), 0], [w, t], [0, t]],
  rtTriangle: (w, t) => [[0, 0], [w, t], [0, t]],
  diamond: (w, t) => [[w / 2, 0], [w, t / 2], [w / 2, t], [0, t / 2]],
  parallelogram: (w, t, a) => { const d = Math.min(w, t) * a(0, 0.25); return [[d, 0], [w, 0], [w - d, t], [0, t]]; },
  trapezoid: (w, t, a) => { const d = Math.min(w, t) * a(0, 0.25); return [[d, 0], [w - d, 0], [w, t], [0, t]]; },
  pentagon: (w, t) => star(5, 1)(w, t).filter((_, i) => i % 2 === 0),
  hexagon: (w, t, a) => { const d = Math.min(w, t) * a(0, 0.25); return [[d, 0], [w - d, 0], [w, t / 2], [w - d, t], [d, t], [0, t / 2]]; },
  octagon: (w, t, a) => { const d = Math.min(w, t) * a(0, 0.29289); return [[d, 0], [w - d, 0], [w, d], [w, t - d], [w - d, t], [d, t], [0, t - d], [0, d]]; },
  homePlate: (w, t, a) => { const d = Math.min(w, t) * a(0, 0.5); return [[0, 0], [w - d, 0], [w, t / 2], [w - d, t], [0, t]]; },
  chevron: (w, t, a) => { const d = Math.min(w, t) * a(0, 0.5); return [[0, 0], [w - d, 0], [w, t / 2], [w - d, t], [0, t], [d, t / 2]]; },
  rightArrow: (w, t, a) => { const s = (t * a(0, 0.5)) / 2, d = Math.min(w, t) * a(1, 0.5); return [[0, t / 2 - s], [w - d, t / 2 - s], [w - d, 0], [w, t / 2], [w - d, t], [w - d, t / 2 + s], [0, t / 2 + s]]; },
  leftArrow: (w, t, a) => POLYGONS.rightArrow(w, t, a).map(([x, y]) => [w - x, y]),
  downArrow: (w, t, a) => POLYGONS.rightArrow(t, w, a).map(([x, y]) => [y, x]),
  upArrow: (w, t, a) => POLYGONS.rightArrow(t, w, a).map(([x, y]) => [y, t - x]),
  star4: star(4, 0.38), star5: star(5, 0.38), star6: star(6, 0.58), star8: star(8, 0.75),
};
/** Where text goes in shapes that are not rectangles: the room left free at the top, right, bottom, and left. */
const ROOM = { ellipse: [15, 15, 15, 15], diamond: [25, 25, 25, 25], triangle: [50, 25, 0, 25], star5: [38, 31, 24, 31], hexagon: [12, 12, 12, 12], chevron: [0, 25, 0, 25], octagon: [9, 9, 9, 9] };
const LINES = ['line', 'straightConnector1'];

/** The outline of a shape as SVG path data, or undefined for one that is drawn as a rectangle instead. */
function outline(geometry, w, t, cx) {
  if (geometry?.localName === 'custGeom') {
    const paths = els(geometry, 'path');
    const d = paths.map((p) => {
      const sx = w / (num(p, 'w') || w * EMU), sy = t / (num(p, 'h') || t * EMU);
      return kids(p).map((c) => {
        const at = kids(c, 'pt').map((q) => `${Number(attr(q, 'x') ?? 0) * sx} ${Number(attr(q, 'y') ?? 0) * sy}`).join(' ');
        return { moveTo: `M${at}`, lnTo: `L${at}`, cubicBezTo: `C${at}`, quadBezTo: `Q${at}`, close: 'Z' }[c.localName] ?? '';
      }).join('');
    }).join('');
    if (d && !/NaN/.test(d) && !els(geometry, 'arcTo').length) return d;
    cx.missing.add('some shapes');
    return undefined;
  }
  const name = attr(geometry, 'prst') ?? 'rect', guides = geometry ? els(geometry, 'gd') : [];
  const a = (i, or) => { const v = /^val (-?\d+)$/.exec(attr(guides[i], 'fmla') ?? ''); return v ? Number(v[1]) / 100000 : or; };
  if (name === 'ellipse') return `M0 ${t / 2}A${w / 2} ${t / 2} 0 1 1 ${w} ${t / 2}A${w / 2} ${t / 2} 0 1 1 0 ${t / 2}Z`;
  if (name === 'roundRect' || name === 'flowChartAlternateProcess') { const r = Math.min(w, t) * Math.min(0.5, a(0, 0.16667)); return `M${r} 0H${w - r}A${r} ${r} 0 0 1 ${w} ${r}V${t - r}A${r} ${r} 0 0 1 ${w - r} ${t}H${r}A${r} ${r} 0 0 1 0 ${t - r}V${r}A${r} ${r} 0 0 1 ${r} 0Z`; }
  if (LINES.includes(name)) return `M0 0L${w} ${t}`;
  if (/^bentConnector/.test(name)) return `M0 0H${w * a(0, 0.5)}V${t}H${w}`;
  if (/^curvedConnector/.test(name)) return `M0 0C${w / 2} 0 ${w / 2} ${t} ${w} ${t}`;
  if (POLYGONS[name]) return `M${POLYGONS[name](w, t, a).map((p) => p.join(' ')).join('L')}Z`;
  if (!['rect', 'flowChartProcess', 'snip1Rect', 'round1Rect', 'round2SameRect'].includes(name)) cx.missing.add('some shapes');
  return undefined;
}

let ids = 0;
function drawOutline(d, w, t, fill, stroke) {
  const el = svg('svg', { width: w, height: t, class: 'outline', 'aria-hidden': 'true' });
  let inside = 'none';
  if (fill?.stops) {
    const id = `g${++ids}`;
    el.append(svg('linearGradient', { id, gradientTransform: `rotate(${fill.angle} .5 .5)` }, ...fill.stops.map((s) => svg('stop', { offset: `${s.at}%`, 'stop-color': s.c }))));
    inside = `url(#${id})`;
  } else if (fill?.url) {
    const id = `g${++ids}`;
    el.append(svg('clipPath', { id }, svg('path', { d })), svg('image', { href: fill.url, width: w, height: t, preserveAspectRatio: 'none', 'clip-path': `url(#${id})` }));
  } else if (fill) inside = fill.flat;
  const end = (on, name) => {
    if (!on) return undefined;
    const id = `g${++ids}`;
    el.append(svg('marker', { id, viewBox: '0 0 10 10', refX: 8, refY: 5, markerWidth: 5, markerHeight: 5, orient: name }, svg('path', { d: 'M0 0L10 5L0 10Z', fill: stroke.color })));
    return `url(#${id})`;
  };
  el.append(svg('path', { d, fill: inside, stroke: stroke?.color ?? 'none', 'stroke-width': stroke?.width, 'stroke-dasharray': stroke?.dash, 'marker-start': end(stroke?.head, 'auto-start-reverse'), 'marker-end': end(stroke?.tail, 'auto') }));
  return el;
}

function place(el, box, offset) {
  const turn = [box.rot ? `rotate(${box.rot}deg)` : '', box.flipH || box.flipV ? `scale(${box.flipH ? -1 : 1}, ${box.flipV ? -1 : 1})` : ''].filter(Boolean).join(' ');
  Object.assign(el.style, { left: `${(box.x - offset.x) / EMU}px`, top: `${(box.y - offset.y) / EMU}px`, width: `${box.w / EMU}px`, height: `${box.h / EMU}px`, transform: turn });
  return el;
}

// ---- Text ----

const ALIGN = { l: 'left', ctr: 'center', r: 'right', just: 'justify', dist: 'justify' };
const ROMAN = [[1000, 'm'], [900, 'cm'], [500, 'd'], [400, 'cd'], [100, 'c'], [90, 'xc'], [50, 'l'], [40, 'xl'], [10, 'x'], [9, 'ix'], [5, 'v'], [4, 'iv'], [1, 'i']];
function numeral(n, type) {
  let s = String(n);
  if (/^alpha/.test(type)) { s = ''; for (let k = n; k > 0; k = Math.floor((k - 1) / 26)) s = String.fromCharCode(97 + ((k - 1) % 26)) + s; }
  if (/^roman/.test(type)) { s = ''; let k = n; for (const [v, r] of ROMAN) while (k >= v) { s += r; k -= v; } }
  if (/Uc/.test(type)) s = s.toUpperCase();
  return /ParenBoth$/.test(type) ? `(${s})` : /ParenR$/.test(type) ? `${s})` : /Plain$/.test(type) ? s : `${s}.`;
}

const family = (name, cx) => {
  const real = /^\+(mj|mn)/.test(name ?? '') ? cx.theme.fonts[name.slice(1, 3)] : name;
  // The fonts that stand in for Office's own have the same widths.
  const like = { calibri: 'Carlito', cambria: 'Caladea', arial: 'Liberation Sans', 'times new roman': 'Liberation Serif' }[real?.toLowerCase()];
  const kind = /mono|consol|courier/i.test(real ?? '') ? 'monospace' : /times|georgia|cambria|garamond|serif|book/i.test(real ?? '') && !/sans/i.test(real) ? 'serif' : 'sans-serif';
  return [real, like].filter(Boolean).map((n) => JSON.stringify(n)).concat(kind).join(', ');
};

/** Draws a text body. styles are the lists of paragraph styles it follows, the closest first. */
function drawText(body, styles, cx, part, { bodies, ink }) {
  const props = [kid(body, 'bodyPr'), ...bodies];
  const prop = (name, or) => props.map((p) => attr(p, name)).find((v) => v !== undefined) ?? or;
  const fit = kid(props[0] ?? body, 'normAutofit'), scale = num(fit, 'fontScale', 100000) / 100000, tighter = num(fit, 'lnSpcReduction') / 100000;
  const anchor = prop('anchor', 't'), vert = prop('vert', 'horz');
  const box = h('div', { class: 'body', style: {
    padding: ['tIns', 'rIns', 'bIns', 'lIns'].map((n) => `${Number(prop(n, /^[tb]/.test(n) ? 45720 : 91440)) / EMU}px`).join(' '),
    justifyContent: { ctr: 'center', b: 'flex-end' }[anchor] ?? 'flex-start',
    whiteSpace: prop('wrap', 'square') === 'none' ? 'pre' : 'pre-wrap',
    writingMode: vert === 'horz' ? '' : 'vertical-rl', transform: vert === 'vert270' ? 'rotate(180deg)' : '',
  } });
  const own = kid(body, 'lstStyle'), counters = [];
  for (const p of kids(body, 'p')) {
    const pPr = kid(p, 'pPr'), level = num(pPr, 'lvl');
    const chain = [pPr, ...[own, ...styles].map((s) => s && (kid(s, `lvl${level + 1}pPr`) ?? kid(s, 'defPPr')))].filter(Boolean);
    const from = (name) => chain.map((c) => attr(c, name)).find((v) => v !== undefined);
    const part1 = (...names) => { for (const c of chain) { const k = kids(c).find((x) => names.includes(x.localName)); if (k) return k; } return undefined; };
    const defaults = chain.map((c) => kid(c, 'defRPr')).filter(Boolean);
    const look = (rPr) => {
      const all = [rPr, ...defaults].filter(Boolean);
      const get = (name) => all.map((r) => attr(r, name)).find((v) => v !== undefined);
      const child = (name) => all.map((r) => kid(r, name)).find(Boolean);
      const link = rPr && kid(rPr, 'hlinkClick'), size = (Number(get('sz') ?? 1800) / 100) * scale;
      const filled = all.map(fillOf).find(Boolean), raised = Number(get('baseline') ?? 0);
      const c = link && !(rPr && fillOf(rPr)) ? cx.theme.colors.hlink && `#${cx.theme.colors.hlink}` : filled && !(ink && !(rPr && fillOf(rPr))) ? paint(filled, cx, part)?.flat : ink;
      return { size, link, css: {
        fontSize: `${raised ? size * 0.66 : size}px`, fontFamily: family(attr(child('latin'), 'typeface') ?? '+mn-lt', cx), color: c ?? cx.ink,
        fontWeight: ['1', 'true'].includes(get('b')) ? '700' : '400', fontStyle: ['1', 'true'].includes(get('i')) ? 'italic' : 'normal',
        textDecoration: [link || (get('u') ?? 'none') !== 'none' ? 'underline' : '', (get('strike') ?? 'noStrike') !== 'noStrike' ? 'line-through' : ''].join(' ').trim() || 'none',
        textTransform: get('cap') === 'all' ? 'uppercase' : 'none', letterSpacing: get('spc') ? `${Number(get('spc')) / 100}px` : '',
        verticalAlign: raised > 0 ? 'super' : raised < 0 ? 'sub' : '',
      } };
    };
    const runs = kids(p).filter((r) => ['r', 'br', 'fld'].includes(r.localName));
    const start = look(runs.length ? kid(runs[0], 'rPr') : kid(p, 'endParaRPr'));
    const space = (name) => { const s = part1(name), pts = s && kid(s, 'spcPts'), pct = s && kid(s, 'spcPct'); return pts ? (num(pts, 'val') / 100) * scale : pct ? (num(pct, 'val') / 100000) * start.size * 1.2 : 0; };
    const lead = part1('lnSpc'), exact = lead && kid(lead, 'spcPts');
    const left = Number(from('marL') ?? 0) / EMU, indent = Number(from('indent') ?? 0) / EMU;
    const line = h('div', { class: 'par', style: {
      fontSize: start.css.fontSize, fontFamily: start.css.fontFamily, textAlign: ALIGN[from('algn')] ?? 'left', direction: from('rtl') === '1' ? 'rtl' : '',
      marginTop: box.childElementCount ? `${space('spcBef')}px` : '0', marginBottom: `${space('spcAft')}px`, paddingLeft: `${Math.max(0, left)}px`, textIndent: `${indent}px`,
      lineHeight: exact ? `${num(exact, 'val') / 100}px` : String(1.2 * Math.max(0.5, num(lead && kid(lead, 'spcPct'), 'val', 100000) / 100000 - tighter)),
    } });
    const sign = part1('buNone', 'buChar', 'buAutoNum', 'buBlip');
    const auto = sign?.localName === 'buAutoNum' && runs.length;
    if (auto) { counters[level] = counters[level] === undefined ? num(sign, 'startAt', 1) : counters[level] + 1; counters.length = level + 1; }
    else if (runs.length) counters.length = Math.min(counters.length, level);
    if (sign && sign.localName !== 'buNone' && runs.length) {
      const font = attr(part1('buFont'), 'typeface') ?? '', glyph = attr(sign, 'char') ?? '•';
      const mark = auto ? numeral(counters[level], attr(sign, 'type') ?? '') : /wingdings|symbol|webdings/i.test(font) || glyph >= '\ue000' && glyph <= '\uf8ff' ? ({ 'ü': '✓', 'Ø': '➢', q: '❑', 'v': '❖' }[glyph] ?? '▪') : glyph;
      line.append(h('span', { class: 'mark', text: mark, style: { ...start.css, textDecoration: 'none', color: color(part1('buClr'), cx) ?? start.css.color, fontSize: `${start.size * (num(part1('buSzPct'), 'val', 100000) / 100000)}px`, minWidth: `${Math.max(0, -indent)}px` } }));
    }
    for (const r of runs) {
      if (r.localName === 'br') { line.append(h('br')); continue; }
      const s = look(kid(r, 'rPr'));
      const say = r.localName === 'fld' && attr(r, 'type') === 'slidenum' ? String(cx.number) : text(kid(r, 't'));
      const url = s.link && cx.zip.rels(part).get(attr(s.link, 'r:id'));
      line.append(url?.external && /^(https?|mailto):/i.test(url.path) ? h('a', { href: url.path, text: say, style: s.css }) : h('span', { text: say, style: s.css }));
    }
    if (!runs.length) line.append('\u200b');
    box.append(line);
  }
  return box;
}

// ---- Everything on a slide ----

function drawTable(tbl, cx, part, w) {
  const grid = els(tbl, 'gridCol').map((c) => num(c, 'w')), total = grid.reduce((a, b) => a + b, 0) || 1;
  const pr = kid(tbl, 'tblPr'), styled = Boolean(kid(pr ?? tbl, 'tableStyleId')), on = (n) => attr(pr, n) === '1';
  const accent = `#${cx.theme.colors.accent1 ?? '4472C4'}`, paper = `#${cx.theme.colors[cx.map.bg1 ?? 'lt1'] ?? 'FFFFFF'}`;
  const rows = kids(tbl, 'tr').map((r, i) => {
    const head = i === 0 && on('firstRow'), banded = on('bandRow') && (i - (on('firstRow') ? 1 : 0)) % 2 === 0;
    return h('tr', { style: { height: `${num(r, 'h') / EMU}px` } }, ...kids(r, 'tc').filter((c) => attr(c, 'hMerge') !== '1' && attr(c, 'vMerge') !== '1').map((c) => {
      const tcPr = kid(c, 'tcPr'), fill = fillOf(tcPr);
      // Table styles live in a part of their own; this is the look of the usual one.
      const css = { background: fill ? paint(fill, cx, part)?.css ?? 'none' : !styled ? 'none' : head ? accent : `color-mix(in srgb, ${accent} ${banded ? 28 : 12}%, ${paper})`, verticalAlign: { ctr: 'middle', b: 'bottom' }[attr(tcPr, 'anchor')] ?? 'top' };
      for (const [n, side] of [['lnL', 'Left'], ['lnR', 'Right'], ['lnT', 'Top'], ['lnB', 'Bottom']]) {
        const ln = tcPr && kid(tcPr, n), edge = ln && fillOf(ln)?.localName !== 'noFill' && paint(fillOf(ln), cx)?.flat;
        css[`border${side}`] = edge ? `${Math.max(0.75, num(ln, 'w', 12700) / EMU)}px solid ${edge}` : styled && !ln ? `1px solid ${paper}` : 'none';
      }
      const inset = h('div'); inset.append(...drawText(kid(c, 'txBody'), [cx.other], cx, part, { bodies: [], ink: styled && head && !fill ? paper : undefined }).children);
      css.padding = `${num(tcPr, 'marT', 45720) / EMU}px ${num(tcPr, 'marR', 91440) / EMU}px ${num(tcPr, 'marB', 45720) / EMU}px ${num(tcPr, 'marL', 91440) / EMU}px`;
      if (styled && head) css.fontWeight = '700';
      return h(head ? 'th' : 'td', { colspan: attr(c, 'gridSpan'), rowspan: attr(c, 'rowSpan'), style: css }, inset);
    }));
  });
  return h('table', { style: { width: `${w}px` } }, h('colgroup', {}, ...grid.map((g) => h('col', { style: { width: `${(g / total) * 100}%` } }))), h('tbody', {}, ...rows));
}

function drawShape(shape, cx, part, level, offset) {
  const ph = placeholder(shape), above = ph ? [inherited(level.layout, ph), inherited(level.master, ph, true)].filter(Boolean) : [];
  const box = boxOf(shape) ?? above.map(boxOf).find(Boolean);
  if (!box) return undefined;
  const w = box.w / EMU, t = box.h / EMU, el = place(h('div', { class: 'shape-box' }), box, offset);
  const alt = attr(kids(shape)[0] && kid(kids(shape)[0], 'cNvPr'), 'descr');
  if (shape.localName === 'pic') {
    const url = picture(cx, kid(kid(shape, 'blipFill'), 'blip'), part), crop = kid(kid(shape, 'blipFill'), 'srcRect');
    if (!url) { el.classList.add('absent'); el.append(alt || 'Picture'); return el; }
    const [l, r, a, b] = ['l', 'r', 't', 'b'].map((n) => num(crop, n) / 100000), sx = 1 / Math.max(0.01, 1 - l - r), sy = 1 / Math.max(0.01, 1 - a - b);
    const round = attr(kid(kid(shape, 'spPr') ?? shape, 'prstGeom'), 'prst'), line = shapeLine(shape, cx);
    el.append(h('div', { class: 'crop', style: { borderRadius: round === 'ellipse' ? '50%' : round === 'roundRect' ? `${Math.min(w, t) * 0.1667}px` : '', outline: line ? `${line.width}px solid ${line.color}` : '' } },
      h('img', { src: url, alt: alt ?? '', style: { width: `${sx * 100}%`, height: `${sy * 100}%`, left: `${-l * sx * 100}%`, top: `${-a * sy * 100}%` } })));
    return el;
  }
  const own = kid(shape, 'spPr');
  const source = [shape, ...above], filled = source.find((s) => fillOf(kid(s, 'spPr')) || kid(s, 'style')), lined = source.find((s) => kid(kid(s, 'spPr') ?? s, 'ln') || kid(s, 'style'));
  const fill = filled && shapeFill(filled, cx, part), stroke = lined && shapeLine(lined, cx);
  const geometry = [own, ...above.map((s) => kid(s, 'spPr'))].map((s) => s && (kid(s, 'prstGeom') ?? kid(s, 'custGeom'))).find(Boolean);
  if (fill || stroke) {
    const d = outline(geometry, w, t, cx);
    if (d) el.append(drawOutline(d, w, t, /connector|^line$/i.test(attr(geometry, 'prst') ?? '') ? undefined : fill, stroke));
    else { if (fill) el.style.background = fill.css; if (stroke) { el.style.outline = `${stroke.width}px ${stroke.dash ? 'dashed' : 'solid'} ${stroke.color}`; el.style.outlineOffset = `${-stroke.width / 2}px`; } }
  }
  const body = kid(shape, 'txBody');
  if (body && els(body, 'p').some((p) => kids(p).some((r) => ['r', 'fld', 'br'].includes(r.localName)))) {
    const type = !ph ? cx.other : /title/i.test(ph.type) && ph.type !== 'subTitle' ? cx.titles : ['dt', 'ftr', 'sldNum'].includes(ph.type) ? cx.other : cx.bodies;
    const bodies = above.map((s) => kid(s, 'txBody'));
    const ref = kid(kid(shape, 'style') ?? shape, 'fontRef');
    const words = drawText(body, [...bodies.map((b) => b && kid(b, 'lstStyle')), type, ph ? undefined : cx.defaults].filter(Boolean), cx, part, { bodies: bodies.map((b) => b && kid(b, 'bodyPr')).filter(Boolean), ink: color(ref, cx) });
    const room = ROOM[attr(geometry, 'prst')];
    if (room) words.style.inset = room.map((v) => `${v}%`).join(' ');
    // Text of a mirrored shape is not mirrored.
    if (box.flipH || box.flipV) words.style.transform = `scale(${box.flipH ? -1 : 1}, ${box.flipV ? -1 : 1})`;
    el.append(words);
  }
  return el;
}

function drawTree(tree, cx, part, level, into, offset = { x: 0, y: 0 }) {
  for (const s of kids(tree)) {
    if (attr(kids(s)[0] && kid(kids(s)[0], 'cNvPr'), 'hidden') === '1') continue;
    if (s.localName === 'AlternateContent') {
      const c = kid(s, 'Fallback') ?? kid(s, 'Choice');
      if (c) drawTree(c, cx, part, level, into, offset);
    } else if (s.localName === 'grpSp') {
      const pr = kid(s, 'grpSpPr'), x = pr && kid(pr, 'xfrm'), box = readXfrm(x);
      if (!box) { drawTree(s, cx, part, level, into, offset); continue; }
      const from = { x: num(kid(x, 'chOff'), 'x'), y: num(kid(x, 'chOff'), 'y') }, w = num(kid(x, 'chExt'), 'cx') || box.w, t = num(kid(x, 'chExt'), 'cy') || box.h;
      const el = place(h('div', { class: 'shape-box' }), box, offset), inner = h('div', { class: 'shape-box', style: { left: '0', top: '0', transformOrigin: '0 0', transform: `scale(${box.w / (w || 1)}, ${box.h / (t || 1)})` } });
      drawTree(s, { ...cx, group: paint(fillOf(pr), cx, part) ?? cx.group }, part, level, inner, from);
      el.append(inner);
      into.append(el);
    } else if (s.localName === 'graphicFrame') {
      const box = boxOf(s), table = els(s, 'tbl')[0], ref = els(s, 'chart')[0];
      if (!box) continue;
      const el = place(h('div', { class: 'shape-box' }), box, offset), path = ref && cx.zip.rels(part).get(attr(ref, 'r:id'))?.path;
      const chart = path && cx.zip.has(path) && readChart(cx.zip.xml(path));
      if (table) el.append(drawTable(table, cx, part, box.w / EMU));
      else if (chart) {
        if (chart.series.length > 1 && ['pie', 'doughnut'].includes(chart.type)) cx.missing.add('some series of charts');
        el.append(drawChart(chart, box.w / EMU, box.h / EMU, chartColors(chart, cx)));
      }
      else { cx.missing.add(ref ? 'some charts' : 'diagrams or embedded objects'); el.classList.add('absent'); el.append(ref ? 'Chart' : 'Diagram or object'); }
      into.append(el);
    } else if (['sp', 'pic', 'cxnSp'].includes(s.localName)) {
      const el = drawShape(s, cx, part, level, offset);
      if (el) into.append(el);
    }
  }
}

function chartColors(chart, cx) {
  const accent = (i) => `#${cx.theme.colors[`accent${(i % 6) + 1}`] ?? '4472C4'}`;
  const own = (node) => { const pr = node && kid(node, 'spPr'); return pr && (paint(fillOf(pr), cx)?.flat ?? paint(fillOf(kid(pr, 'ln')), cx)?.flat); };
  return {
    ink: cx.ink, font: family('+mn-lt', cx),
    series: chart.series.map((s, i) => own(s.el) ?? accent(i)),
    points: (chart.series[0] ? chart.categories.map((_, i) => own(kids(chart.series[0].el, 'dPt').find((p) => attr(kid(p, 'idx'), 'val') === String(i))) ?? accent(i)) : []),
  };
}

const holdersAside = (tree) => ({ childNodes: kids(tree).filter((s) => !placeholder(s)) });

/** The slides of a deck. Pictures are shared between slides, and let go with close(). */
export function openSlides(zip) {
  const paths = slidePaths(zip), size = slideSize(zip), urls = new Map(), missing = new Set(), themes = new Map();
  const defaults = kid(zip.xml('ppt/presentation.xml').documentElement, 'defaultTextStyle');
  const draw = (index) => {
    const path = paths[index], layout = related(zip, path, 'slideLayout'), master = related(zip, layout, 'slideMaster');
    const el = h('div', { class: 'slide', style: { width: `${size.w / EMU}px`, height: `${size.h / EMU}px` } });
    const themePath = related(zip, master, 'theme');
    if (!themes.has(themePath)) themes.set(themePath, readTheme(zip, themePath));
    const roots = [path, layout, master].map((p) => p && zip.xml(p).documentElement);
    const map = {};
    for (const m of [roots[2] && kid(roots[2], 'clrMap'), ...[roots[1], roots[0]].map((r) => { const o = r && kid(r, 'clrMapOvr'); return o && kid(o, 'overrideClrMapping'); })]) for (const a of m ? Array.from(m.attributes) : []) map[a.name] = a.value;
    const styles = roots[2] && kid(roots[2], 'txStyles'), style = (n) => styles && kid(styles, n);
    const cx = { zip, urls, missing, theme: themes.get(themePath), map, number: index + 1, titles: style('titleStyle'), bodies: style('bodyStyle'), other: style('otherStyle'), defaults };
    cx.ink = `#${cx.theme.colors[map.tx1 ?? 'dk1'] ?? '000000'}`;
    el.style.color = cx.ink;
    [path, layout, master].some((p, i) => {
      const bg = roots[i] && kid(kid(roots[i], 'cSld'), 'bg');
      if (!bg) return false;
      const pr = kid(bg, 'bgPr'), ref = kid(bg, 'bgRef'), idx = num(ref, 'idx');
      const fill = pr ? paint(fillOf(pr), cx, p) : idx > 1000 ? paint(cx.theme.backs[idx - 1001], cx, themePath, color(ref, cx)?.slice(1)) : undefined;
      const flat = ref && color(ref, cx);
      el.style.background = fill?.css ?? flat ?? '#fff';
      return true;
    });
    const trees = [path, layout, master].map((p) => p && shapeTree(zip, p));
    const level = { layout: trees[1] ? kids(trees[1]) : [], master: trees[2] ? kids(trees[2]) : [] };
    const shows = (r) => r && attr(r, 'showMasterSp') !== '0';
    if (shows(roots[0]) && shows(roots[1]) && trees[2]) drawTree(holdersAside(trees[2]), cx, master, level, el);
    if (shows(roots[0]) && trees[1]) drawTree(holdersAside(trees[1]), cx, layout, level, el);
    drawTree(trees[0], cx, path, level, el);
    return el;
  };
  return { paths, size: { w: size.w / EMU, h: size.h / EMU }, draw, missing, close: () => { for (const u of urls.values()) URL.revokeObjectURL(u); urls.clear(); } };
}
