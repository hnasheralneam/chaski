// How the parts of a PowerPoint file hang together. The tools and the viewer both use it.
import { Package, els, kid, kids, text } from './zip.mjs';

export const PRES = 'ppt/presentation.xml';
export const EMU = 12700; // units in a point

export function openDeck(bytes) {
  const zip = new Package(bytes);
  if (!zip.has(PRES)) throw new Error('this is not a .pptx presentation');
  return zip;
}

/** The slides in their order. Sections name the slides again elsewhere, so only the list itself counts. */
export function slidePaths(zip) {
  const list = kid(zip.xml(PRES).documentElement, 'sldIdLst'), rels = zip.rels(PRES);
  return (list ? kids(list, 'sldId') : []).map((s) => rels.get(s.getAttribute('r:id'))?.path).filter((p) => p && zip.has(p));
}

/** The first part of a type that a part refers to. */
export const related = (zip, path, type) => (path ? [...zip.rels(path).values()].find((r) => r.type === type && !r.external && zip.has(r.path))?.path : undefined);

export function slideSize(zip) {
  const s = kid(zip.xml(PRES).documentElement, 'sldSz');
  return { w: Number(s?.getAttribute('cx')) || 12192000, h: Number(s?.getAttribute('cy')) || 6858000 };
}

export const shapeTree = (zip, path) => els(zip.xml(path), 'spTree')[0];

const NAMES = ['nvSpPr', 'nvPicPr', 'nvGraphicFramePr', 'nvGrpSpPr', 'nvCxnSpPr'];
const names = (shape) => kids(shape).find((k) => NAMES.includes(k.localName));
export const drawingProps = (shape) => { const n = names(shape); return n && kid(n, 'cNvPr'); };

/** What a shape is a placeholder for, or undefined. */
export function placeholder(shape) {
  const n = names(shape), nv = n && kid(n, 'nvPr'), ph = nv && kid(nv, 'ph');
  return ph ? { type: ph.getAttribute('type') || 'obj', idx: ph.getAttribute('idx') || '0' } : undefined;
}

const kind = (type) => ({ ctrTitle: 'title', title: 'title', dt: 'dt', ftr: 'ftr', sldNum: 'sldNum', hdr: 'hdr' })[type] ?? 'body';

/** The placeholder of a layout or master that one on a slide takes its place and format from. */
export function inherited(shapes, ph, master = false) {
  const all = shapes.map((el) => ({ el, ph: placeholder(el) })).filter((x) => x.ph);
  const same = master ? undefined : all.find((x) => x.ph.idx === ph.idx && kind(x.ph.type) === kind(ph.type));
  return (same ?? all.find((x) => x.ph.type === ph.type) ?? all.find((x) => kind(x.ph.type) === kind(ph.type) && (master || kind(ph.type) !== 'body')))?.el;
}

/** The place of a shape in EMU, if it says so itself. */
export function boxOf(shape) {
  const pr = kid(shape, 'spPr') ?? kid(shape, 'grpSpPr');
  return readXfrm((pr && kid(pr, 'xfrm')) ?? kid(shape, 'xfrm'));
}

export function readXfrm(x) {
  const off = x && kid(x, 'off'), ext = x && kid(x, 'ext');
  if (!off || !ext) return undefined;
  const n = (el, a) => Number(el.getAttribute(a)) || 0;
  return { x: n(off, 'x'), y: n(off, 'y'), w: n(ext, 'cx'), h: n(ext, 'cy'), rot: n(x, 'rot') / 60000, flipH: x.getAttribute('flipH') === '1', flipV: x.getAttribute('flipV') === '1' };
}

export const paragraphText = (p) => kids(p).map((r) => (r.localName === 'br' ? '\n' : ['r', 'fld'].includes(r.localName) ? text(kid(r, 't')) : '')).join('');

export const tableRows = (tbl) => kids(tbl, 'tr').map((r) => kids(r, 'tc').map((c) => els(c, 'p').map(paragraphText).join('\n')));

const CHARTS = { barChart: 'bar', bar3DChart: 'bar', lineChart: 'line', line3DChart: 'line', pieChart: 'pie', pie3DChart: 'pie', doughnutChart: 'doughnut', areaChart: 'area', area3DChart: 'area' };

/** The values that a chart was saved with, or undefined for a kind that is not known here. */
export function readChart(doc) {
  const area = els(doc, 'plotArea')[0];
  const plots = area ? kids(area).filter((k) => k.localName.endsWith('Chart')) : [];
  if (!plots.length || plots.some((p) => !CHARTS[p.localName])) return undefined;
  const points = (el) => {
    const cache = el && (els(el, 'strCache')[0] ?? els(el, 'numCache')[0] ?? els(el, 'strLit')[0] ?? els(el, 'numLit')[0]);
    const out = Array(Math.min(10000, Number(cache && kid(cache, 'ptCount')?.getAttribute('val')) || 0));
    if (cache) for (const p of kids(cache, 'pt')) out[Number(p.getAttribute('idx'))] = text(kid(p, 'v'));
    return Array.from(out, (v) => v ?? '');
  };
  const series = plots.flatMap((p) => kids(p, 'ser').map((s) => ({
    el: s, type: CHARTS[p.localName],
    name: points(kid(s, 'tx'))[0] ?? '',
    categories: points(kid(s, 'cat')),
    values: points(kid(s, 'val')).map((v) => (v === '' ? null : Number(v))),
  })));
  const val = (el, name) => el && kid(el, name)?.getAttribute('val');
  const titles = els(doc, 'chart')[0] && kid(els(doc, 'chart')[0], 'title');
  return {
    type: CHARTS[plots[0].localName], horizontal: val(plots[0], 'barDir') === 'bar', grouping: val(plots[0], 'grouping') ?? '', legend: els(doc, 'legend').length > 0,
    title: titles ? els(titles, 'p').map(paragraphText).join(' ') : '', labels: els(plots[0], 'showVal').some((v) => v.getAttribute('val') === '1'),
    categories: series.map((s) => s.categories).reduce((a, b) => (b.length > a.length ? b : a), []), series,
  };
}

/** What a speaker reads out; the number and date on the notes page are left out. */
export function notesOf(zip, slide) {
  const path = related(zip, slide, 'notesSlide');
  if (!path) return '';
  const body = kids(shapeTree(zip, path), 'sp').find((s) => placeholder(s)?.type === 'body');
  return body ? els(body, 'p').map(paragraphText).join('\n').trim() : '';
}

export function readPptx(bytes) {
  const zip = openDeck(bytes);
  return slidePaths(zip).map((path, i) => {
    const rels = zip.rels(path), lines = [];
    const walk = (node) => {
      for (const s of kids(node)) {
        const ph = placeholder(s);
        if (ph && ['sldNum', 'dt', 'ftr'].includes(ph.type)) continue;
        if (s.localName === 'grpSp') walk(s);
        else if (s.localName === 'AlternateContent') { const c = kid(s, 'Choice') ?? kid(s, 'Fallback'); if (c) walk(c); }
        else if (s.localName === 'pic') lines.push(`[Picture${drawingProps(s)?.getAttribute('descr') ? `: ${drawingProps(s).getAttribute('descr')}` : ''}]`);
        else if (s.localName === 'graphicFrame') {
          const table = els(s, 'tbl')[0], ref = els(s, 'chart')[0];
          const part = ref && rels.get(ref.getAttribute('r:id'))?.path;
          const chart = part && zip.has(part) && readChart(zip.xml(part));
          if (table) lines.push(...tableRows(table).map((r) => `| ${r.map((c) => c.replaceAll('\n', ' ').replaceAll('|', '\\|')).join(' | ')} |`));
          else if (chart) lines.push(`[Chart: ${chart.type}${chart.title ? `, ${chart.title}` : ''}]`, ...chart.series.map((r) => `${r.name || 'Values'}: ${r.values.map((v, n) => `${chart.categories[n] ?? n + 1} = ${v ?? ''}`).join('; ')}`));
          else lines.push('[Diagram or object]', ...els(s, 't').map(text));
        } else if (s.localName === 'sp') {
          const body = kid(s, 'txBody');
          for (const p of body ? kids(body, 'p') : []) {
            const t = paragraphText(p);
            if (t.trim()) lines.push(/title/i.test(ph?.type ?? '') && ph.type !== 'subTitle' ? `# ${t}` : '  '.repeat(Number(kid(p, 'pPr')?.getAttribute('lvl')) || 0) + t);
          }
        }
      }
    };
    walk(shapeTree(zip, path));
    const said = notesOf(zip, path);
    return `## Slide ${i + 1}${zip.xml(path).documentElement.getAttribute('show') === '0' ? ' (hidden)' : ''}\n${lines.join('\n')}${said ? `\n[Notes] ${said}` : ''}`;
  }).join('\n\n');
}
