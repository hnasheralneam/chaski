// Draws the charts that slides usually hold, from the values saved with them.
import { svg } from './draw.js';

const nice = (v) => { const e = 10 ** Math.floor(Math.log10(v)), f = v / e; return (f <= 1 ? 1 : f <= 2 ? 2 : f <= 2.5 ? 2.5 : f <= 5 ? 5 : 10) * e; };
const say = (v) => Number(v.toPrecision(12)).toLocaleString(undefined, { maximumFractionDigits: 4 });
const cut = (s, room, size) => { const n = Math.max(3, Math.floor(room / (size * 0.5))); return s.length > n ? `${s.slice(0, n - 1)}…` : s; };

export function drawChart(chart, w, t, look) {
  const el = svg('svg', { width: w, height: t, viewBox: `0 0 ${w} ${t}`, role: 'img', 'aria-label': `Chart${chart.title ? `: ${chart.title}` : ''}. ${chart.series.map((s) => `${s.name || 'Values'}: ${s.values.map((v, i) => `${chart.categories[i] ?? i + 1} ${v ?? 'none'}`).join(', ')}`).join('. ')}`, style: `font-family:${look.font.replaceAll('"', "'")}`, class: 'chart' });
  const size = 14, soft = { fill: look.ink, 'fill-opacity': 0.75, 'font-size': size };
  const word = (x, y, s, more = {}) => { const e = svg('text', { x, y, 'text-anchor': 'middle', ...soft, ...more }); e.textContent = s; el.append(e); };
  let top = 6;
  if (chart.title) { word(w / 2, 20, chart.title, { 'font-size': 18, 'fill-opacity': 1 }); top = 34; }
  const round = chart.type === 'pie' || chart.type === 'doughnut';
  const names = round ? chart.categories : chart.series.map((s) => s.name), colors = round ? look.points : look.series;
  if (chart.legend && names.length) {
    const wide = names.map((n) => Math.min(w / names.length, 30 + n.length * size * 0.5));
    const y = round ? t - 10 : top + 12;
    let x = Math.max(0, (w - wide.reduce((a, b) => a + b, 0)) / 2);
    names.forEach((n, i) => { el.append(svg('rect', { x, y: y - 10, width: 10, height: 10, rx: 2, fill: colors[i] })); word(x + 15, y, cut(n, wide[i] - 24, size), { 'text-anchor': 'start' }); x += wide[i]; });
    if (round) t -= 26; else top += 26;
  }
  if (round) return pie(el, chart, w, t, top, look, word);

  const stacked = /stacked/i.test(chart.grouping), whole = /percent/i.test(chart.grouping), n = Math.max(1, chart.categories.length, ...chart.series.map((s) => s.values.length));
  const sums = Array.from({ length: n }, (_, i) => chart.series.reduce((a, s) => a + Math.abs(s.values[i] ?? 0), 0) || 1);
  const at = (s, i) => (whole ? ((s.values[i] ?? 0) / sums[i]) * 100 : s.values[i]);
  const edges = Array.from({ length: n }, (_, i) => chart.series.reduce(([lo, hi], s) => { const v = at(s, i) ?? 0; return stacked ? [lo + Math.min(0, v), hi + Math.max(0, v)] : [Math.min(lo, v), Math.max(hi, v)]; }, [0, 0]));
  let lo = Math.min(...edges.map((e) => e[0])), hi = Math.max(...edges.map((e) => e[1]));
  if (lo === hi) hi = 1;
  const step = nice((hi - lo) / 5);
  lo = Math.floor(lo / step) * step; hi = whole ? 100 : Math.ceil(hi / step) * step;
  const values = chart.labels && !stacked, flat = chart.horizontal;
  const longest = Math.max(...chart.categories.map((c) => c.length), 1) * size * 0.5;
  const area = { l: flat ? Math.min(w * 0.35, longest + 14) : values ? 8 : 12 + say(hi).length * size * 0.55, r: w - (flat && values ? 44 : 10), t: top + (values ? 20 : 8), b: t - (flat && values ? 6 : 26) };
  const pos = (v) => (flat ? area.l + ((v - lo) / (hi - lo)) * (area.r - area.l) : area.b - ((v - lo) / (hi - lo)) * (area.b - area.t));
  const slot = (flat ? area.b - area.t : area.r - area.l) / n, mid = (i) => (flat ? area.t : area.l) + slot * (i + 0.5);
  if (!values) for (let v = lo; v <= hi + step / 2; v += step) {
    const p = pos(v);
    el.append(svg('line', { ...(flat ? { x1: p, x2: p, y1: area.t, y2: area.b } : { x1: area.l, x2: area.r, y1: p, y2: p }), stroke: look.ink, 'stroke-opacity': 0.15 }));
    word(flat ? p : area.l - 6, flat ? area.b + 16 : p + 4, say(v) + (whole ? '%' : ''), { 'font-size': 12, 'text-anchor': flat ? 'middle' : 'end' });
  }
  const every = flat ? 1 : Math.max(1, Math.ceil(n / Math.max(1, (area.r - area.l) / Math.min(90, longest + 10))));
  chart.categories.forEach((c, i) => { if (i % every === 0) word(flat ? area.l - 8 : mid(i), flat ? mid(i) + 5 : area.b + 18, cut(c, flat ? area.l - 10 : slot * every, size), { 'text-anchor': flat ? 'end' : 'middle' }); });

  const bars = chart.series.filter((s) => s.type === 'bar').length, up = Array(n).fill(0), down = Array(n).fill(0);
  let bar = 0;
  chart.series.forEach((s, k) => {
    const points = [];
    for (let i = 0; i < n; i++) {
      const v = at(s, i);
      if (v == null || !Number.isFinite(v)) { points.push(null); continue; }
      const base = stacked ? (v < 0 ? down : up)[i] : 0;
      if (stacked) (v < 0 ? down : up)[i] += v;
      const a = pos(base), b = pos(base + v);
      points.push([mid(i), b, a]);
      if (s.type === 'bar') {
        const wide = slot * 0.62 / (stacked ? 1 : bars), x = mid(i) - slot * 0.31 + (stacked ? 0 : bar * wide);
        el.append(svg('rect', { ...(flat ? { x: Math.min(a, b), y: x, width: Math.abs(b - a), height: wide } : { x, y: Math.min(a, b), width: wide, height: Math.abs(b - a) }), fill: look.series[k] }));
        if (values) word(flat ? b + (v < 0 ? -6 : 6) : x + wide / 2, flat ? x + wide / 2 + 5 : v < 0 ? b + 16 : b - 6, say(s.values[i]), { 'fill-opacity': 1, ...(flat ? { 'text-anchor': v < 0 ? 'end' : 'start' } : {}) });
      } else if (values) word(mid(i), b - 10, say(s.values[i]), { 'fill-opacity': 1 });
    }
    if (s.type === 'bar') { bar++; return; }
    const known = points.filter(Boolean);
    if (s.type === 'area' && known.length) el.append(svg('path', { d: `M${known.map((p) => `${p[0]} ${p[1]}`).join('L')}L${known.reverse().map((p) => `${p[0]} ${p[2]}`).join('L')}Z`, fill: look.series[k], 'fill-opacity': stacked ? 1 : 0.7 }));
    else {
      el.append(svg('path', { d: points.map((p, i) => (p ? `${points[i - 1] ? 'L' : 'M'}${p[0]} ${p[1]}` : '')).join(''), fill: 'none', stroke: look.series[k], 'stroke-width': 2.75, 'stroke-linejoin': 'round' }));
      for (const p of known) el.append(svg('circle', { cx: p[0], cy: p[1], r: 3.5, fill: look.series[k] }));
    }
  });
  const zero = pos(Math.max(lo, 0));
  el.append(svg('line', { ...(flat ? { x1: zero, x2: zero, y1: area.t, y2: area.b } : { x1: area.l, x2: area.r, y1: zero, y2: zero }), stroke: look.ink, 'stroke-opacity': 0.6 }));
  return el;
}

function pie(el, chart, w, t, top, look, word) {
  const values = (chart.series[0]?.values ?? []).map((v) => Math.max(0, v ?? 0)), total = values.reduce((a, b) => a + b, 0) || 1;
  const x = w / 2, y = (top + t) / 2, r = Math.max(10, Math.min(w / 2 - 40, (t - top) / 2 - 24)), hole = chart.type === 'doughnut' ? r * 0.55 : 0;
  const spot = (a, d) => `${x + d * Math.sin(a)} ${y - d * Math.cos(a)}`;
  let from = 0;
  values.forEach((v, i) => {
    if (!v) return;
    // A full circle cannot be one arc.
    const to = from + Math.min(v / total, 0.99999) * 2 * Math.PI, big = to - from > Math.PI ? 1 : 0;
    el.append(svg('path', { d: `M${spot(from, r)}A${r} ${r} 0 ${big} 1 ${spot(to, r)}L${spot(to, hole)}${hole ? `A${hole} ${hole} 0 ${big} 0 ${spot(from, hole)}` : ''}Z`, fill: look.points[i] }));
    const [lx, ly] = spot((from + to) / 2, r + 17).split(' ').map(Number);
    word(lx, ly + 5, `${Math.round((v / total) * 100)}%`, { 'fill-opacity': 1 });
    from = to;
  });
  return el;
}
