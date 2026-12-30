// Creates and changes PowerPoint files. Slides are made with the layouts of the deck, so that they look like the rest
// of it and stay editable; every part that is not touched stays as it was.
import { marked } from 'marked';
import { NS_A, NS_P, GROUP, HEAD, PKG_REL, REL, ROOT, THEME_TYPE, TYPE, newDeck, notesMaster, notesSlide, themeXml } from './deck-template.mjs';
import { PRES, boxOf, inherited, notesOf, openDeck, paragraphText, placeholder, related, shapeTree, slidePaths, slideSize } from './deck.mjs';
import { chartBook, chartXml, checkChart } from './chart.mjs';
import { pageList } from './pdf.mjs';
import { replaceText, unescape } from './word.mjs';
import { els, kid, kids, make, parse, relsPath, text } from './zip.mjs';

const TYPES = '[Content_Types].xml';
const KINDS = { title: ['title'], section: ['secHead', 'title'], content: ['obj', 'tx'], two: ['twoObj'], blank: ['blank'] };
const SMALLEST = 0.6; // text shrinks to this share of its size, and then there is too much of it

const esc = (s) => String(s).replace(/[\u0000-\u0008\u000b\u000c\u000e-\u001f]/g, '').replace(/[&<>"]/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' })[c]);
const xfrm = (b, ns = 'a') => `<${ns}:xfrm><a:off x="${Math.round(b.x)}" y="${Math.round(b.y)}"/><a:ext cx="${Math.round(b.w)}" cy="${Math.round(b.h)}"/></${ns}:xfrm>`;

// ---- Parts of the package ----

function addType(zip, path, type) {
  const root = zip.xml(TYPES).documentElement;
  if (!kids(root, 'Override').some((o) => o.getAttribute('PartName') === `/${path}`)) root.appendChild(make(root, 'Override', { PartName: `/${path}`, ContentType: type }));
  zip.touch(TYPES);
}

function addExtension(zip, extension, type) {
  const root = zip.xml(TYPES).documentElement;
  if (kids(root, 'Default').some((d) => d.getAttribute('Extension').toLowerCase() === extension)) return;
  root.insertBefore(make(root, 'Default', { Extension: extension, ContentType: type }), root.firstChild);
  zip.touch(TYPES);
}

function addRel(zip, path, type, target, external = false) {
  const at = relsPath(path);
  if (!zip.has(at)) zip.set(at, `${HEAD}<Relationships xmlns="${PKG_REL}"/>`);
  const root = zip.xml(at).documentElement, taken = kids(root).map((r) => r.getAttribute('Id'));
  let n = taken.length + 1;
  while (taken.includes(`rId${n}`)) n++;
  root.appendChild(make(root, 'Relationship', { Id: `rId${n}`, Type: `${REL}/${type}`, Target: external ? target : `/${target}`, ...(external ? { TargetMode: 'External' } : {}) }));
  zip.touch(at);
  return `rId${n}`;
}

function dropRel(zip, path, id) {
  const root = zip.xml(relsPath(path)).documentElement;
  for (const r of kids(root)) if (r.getAttribute('Id') === id) root.removeChild(r);
  zip.touch(relsPath(path));
}

/** A free name such as ppt/slides/slide4.xml. */
function free(zip, stem, extension) {
  let n = 1;
  while (zip.has(`${stem}${n}.${extension}`)) n++;
  return `${stem}${n}.${extension}`;
}

function reachable(zip, from) {
  const seen = new Set(), todo = [from];
  while (todo.length) for (const r of zip.rels(todo.pop()).values()) if (!r.external && zip.has(r.path) && !seen.has(r.path)) { seen.add(r.path); todo.push(r.path); }
  return seen;
}

/** Removes those of the parts that nothing in the file refers to any more. */
function sweep(zip, parts) {
  const live = reachable(zip, ''), types = zip.xml(TYPES).documentElement;
  for (const p of parts) {
    if (live.has(p)) continue;
    zip.remove(p);
    zip.remove(relsPath(p));
    for (const o of kids(types, 'Override')) if (o.getAttribute('PartName') === `/${p}`) types.removeChild(o);
  }
  zip.touch(TYPES);
}

// ---- Text ----

/** Markdown as paragraphs of runs: { level, sign, runs: [{ text, bold, italic, strike, code, link }] }. */
function paragraphs(markdown) {
  const out = [];
  const add = (runs, more = {}) => out.push({ level: 0, sign: '', runs, ...more });
  const block = (tokens, more) => {
    for (const t of tokens) {
      if (t.type === 'heading') add(inline(t.tokens, { bold: true }), more);
      else if (t.type === 'paragraph' || t.type === 'text') add(inline(t.tokens ?? [t]), more);
      else if (t.type === 'blockquote') for (const q of t.tokens) block([q], more);
      else if (t.type === 'code') for (const l of t.text.split('\n')) add([{ text: l, code: true }], more);
      else if (t.type === 'list') list(t, more?.level === undefined ? 0 : more.level + 1);
      else if (t.type === 'table') throw new Error('text cannot hold a table; give it as table');
    }
  };
  const list = (t, level) => {
    for (const item of t.items) {
      let sign = t.ordered ? 'number' : 'bullet';
      for (const c of item.tokens) {
        if (c.type === 'space') continue;
        if (c.type === 'list') list(c, Math.min(level + 1, 3));
        else { block([c], { level: Math.min(level, 3), sign, start: t.ordered && item === t.items[0] ? Number(t.start) || 1 : undefined }); sign = 'none'; }
      }
    }
  };
  block(marked.lexer(String(markdown)));
  return out;
}

function inline(tokens, style = {}) {
  return tokens.flatMap((t) => {
    switch (t.type) {
      case 'strong': return inline(t.tokens, { ...style, bold: true });
      case 'em': return inline(t.tokens, { ...style, italic: true });
      case 'del': return inline(t.tokens, { ...style, strike: true });
      case 'codespan': return [{ ...style, text: unescape(t.text), code: true }];
      case 'br': return [{ br: true }];
      case 'image': throw new Error('text cannot hold a picture; give its path as image');
      case 'link': return inline(t.tokens, /^(https?|mailto):/i.test(t.href) ? { ...style, link: t.href } : style);
      default: return t.tokens ? inline(t.tokens, style) : [{ ...style, text: unescape(t.text ?? t.raw ?? '').replace(/\n/g, ' ') }];
    }
  });
}
const line = (markdown) => inline(marked.Lexer.lexInline(String(markdown)));

function runsXml(zip, path, runs, { size, color, bold } = {}) {
  return runs.map((r) => {
    if (r.br) return '<a:br/>';
    const attrs = `${size ? ` sz="${size}"` : ''}${r.bold || bold ? ' b="1"' : ''}${r.italic ? ' i="1"' : ''}${r.strike ? ' strike="sngStrike"' : ''}`;
    const link = r.link ? `<a:hlinkClick r:id="${addRel(zip, path, 'hyperlink', r.link, true)}"/>` : '';
    return `<a:r><a:rPr lang="en-US"${attrs}>${color ? `<a:solidFill><a:schemeClr val="${color}"/></a:solidFill>` : ''}${r.code ? '<a:latin typeface="Consolas"/>' : ''}${link}</a:rPr><a:t>${esc(r.text)}</a:t></a:r>`;
  }).join('');
}

function paragraphsXml(zip, path, list) {
  return list.map((p) => {
    const lvl = p.level ? ` lvl="${p.level}"` : '';
    // Bullets come from the layout. Plain text takes its place at the left edge instead.
    const pr = p.sign === 'number' ? `<a:pPr marL="${342900 * (p.level + 1)}" indent="-342900"${lvl}><a:buFont typeface="+mj-lt"/><a:buAutoNum type="arabicPeriod"${p.start > 1 ? ` startAt="${p.start}"` : ''}/></a:pPr>`
      : p.sign === 'bullet' ? `<a:pPr${lvl}/>`
        : `<a:pPr marL="${p.sign === 'none' ? 342900 * (p.level + 1) : 0}" indent="0"${lvl}><a:buNone/></a:pPr>`;
    return `<a:p>${pr}${runsXml(zip, path, p.runs)}</a:p>`;
  }).join('') || '<a:p><a:endParaRPr lang="en-US"/></a:p>';
}

const letters = (s) => [...s].reduce((n, c) => n + (c > '\u2e80' ? 1 : /[A-Z0-9MWmw@%]/.test(c) ? 0.6 : /[il.,:;'|! ]/.test(c) ? 0.27 : 0.5), 0);
const plain = (runs) => runs.map((r) => (r.br ? '\n' : r.text)).join('');

/** How many lines text takes at a size in points and a width in points. */
const linesOf = (s, size, width) => s.split('\n').reduce((n, l) => n + Math.max(1, Math.ceil((letters(l) * size * 1.03) / Math.max(width, size))), 0);

/** The share of its size at which text fits into a box, down to the smallest that can be read. */
function fitting(list, sizes, box) {
  const width = box.w / 12700 - 14.4, height = box.h / 12700 - 7.2;
  for (let scale = 1; ; scale -= 0.05) {
    const tall = list.reduce((n, p, i) => {
      const size = sizes[p.level] * scale;
      return n + linesOf(plain(p.runs), size, width - 24 * (p.level + (p.sign ? 1 : 0))) * size * 1.2 + (i ? size * 0.45 : 0);
    }, 0);
    if (tall <= height) return { scale };
    if (scale <= SMALLEST) return { scale: SMALLEST, over: true };
  }
}
const autofit = (scale) => (scale < 1 ? `<a:bodyPr><a:normAutofit fontScale="${Math.round(scale * 100) * 1000}"/></a:bodyPr>` : '<a:bodyPr><a:normAutofit/></a:bodyPr>');

// ---- Layouts ----

const styleSize = (node, level) => Number(node && kid(kid(node, `lvl${level + 1}pPr`) ?? node, 'defRPr')?.getAttribute('sz')) || 0;

/** What a layout offers: its kind, its places for a title and for content, and the size of their text. */
function readLayout(zip, path) {
  const masterPath = related(zip, path, 'slideMaster');
  const own = kids(shapeTree(zip, path)), above = kids(shapeTree(zip, masterPath));
  const styles = kid(zip.xml(masterPath).documentElement, 'txStyles');
  const places = own.flatMap((el) => {
    const ph = placeholder(el);
    if (!ph) return [];
    const parent = inherited(above, ph, true), box = boxOf(el) ?? (parent && boxOf(parent));
    const heading = ph.type === 'title' || ph.type === 'ctrTitle';
    const lists = [el, parent].map((s) => s && kid(kid(s, 'txBody') ?? s, 'lstStyle'));
    const base = styles && kid(styles, heading ? 'titleStyle' : 'bodyStyle');
    const sizes = [0, 1, 2, 3].map((l) => ([...lists, base].map((s) => styleSize(s, l)).find(Boolean) || 1800) / 100);
    return box ? [{ ph, box, sizes, heading }] : [];
  });
  const type = zip.xml(path).documentElement.getAttribute('type') ?? '';
  return {
    path, type, master: masterPath,
    title: places.find((p) => p.heading), subtitle: places.find((p) => p.ph.type === 'subTitle'),
    content: places.filter((p) => p.ph.type === 'obj' || p.ph.type === 'body').sort((a, b) => a.box.x - b.box.x || a.box.y - b.box.y),
    number: places.find((p) => p.ph.type === 'sldNum'),
  };
}

function layoutsOf(zip, near) {
  const masters = [...zip.rels(PRES).values()].filter((r) => r.type === 'slideMaster').map((r) => r.path);
  const all = masters.flatMap((m) => {
    const rels = zip.rels(m), list = kid(zip.xml(m).documentElement, 'sldLayoutIdLst');
    return (list ? kids(list, 'sldLayoutId') : []).map((l) => rels.get(l.getAttribute('r:id'))?.path).filter((p) => p && zip.has(p)).map((p) => readLayout(zip, p));
  });
  if (!all.length) throw new Error('the presentation has no slide layouts');
  return near ? all.sort((a, b) => Number(b.master === near) - Number(a.master === near)) : all;
}

function pickLayout(layouts, kind) {
  for (const type of KINDS[kind]) { const l = layouts.find((x) => x.type === type); if (l) return l; }
  const need = { content: 1, two: 2, blank: 0 }[kind] ?? 0;
  const able = layouts.filter((l) => l.title && (kind !== 'title' || l.subtitle));
  return able.find((l) => l.content.length === need) ?? able.find((l) => l.content.length) ?? able[0] ?? layouts[0];
}

/** Where content goes: the places of the layout, or halves of the room below the title if it has too few. */
function rooms(layout, count, size) {
  if (layout.content.length >= count) return layout.content.slice(0, count);
  const edge = size.w * 0.056, top = layout.title && layout.type !== 'title' ? layout.title.box.y + layout.title.box.h + size.h * 0.02 : edge;
  const all = layout.content[0]?.box ?? { x: edge, y: top, w: size.w - 2 * edge, h: Math.max(size.h * 0.3, size.h * 0.92 - top) };
  const sizes = layout.content[0]?.sizes ?? [20, 18, 16, 16];
  const w = (all.w - (count - 1) * edge) / count;
  return Array.from({ length: count }, (_, i) => ({ box: { ...all, x: all.x + i * (w + edge), w }, sizes, ph: i === 0 ? layout.content[0]?.ph : undefined }));
}

// ---- Pictures, tables, and charts ----

/** The kind and size of a picture, read from its first bytes. */
export function readPicture(b) {
  const v = new DataView(b.buffer, b.byteOffset, b.byteLength);
  if (b.length > 24 && v.getUint32(0) === 0x89504e47) return { extension: 'png', type: 'image/png', w: v.getUint32(16), h: v.getUint32(20) };
  if (b.length > 10 && v.getUint32(0) === 0x47494638) return { extension: 'gif', type: 'image/gif', w: v.getUint16(6, true), h: v.getUint16(8, true) };
  if (b.length > 4 && v.getUint16(0) === 0xffd8) {
    let turn = 0;
    for (let at = 2; at + 9 < b.length && b[at] === 0xff;) {
      const mark = b[at + 1], length = v.getUint16(at + 2);
      if (mark === 0xe1 && v.getUint32(at + 4) === 0x45786966) turn ||= turnOf(v, at + 10, Math.min(b.length, at + 2 + length));
      if (mark >= 0xc0 && mark <= 0xcf && ![0xc4, 0xc8, 0xcc].includes(mark)) return { extension: 'jpeg', type: 'image/jpeg', w: v.getUint16(at + 7), h: v.getUint16(at + 5), turn };
      at += 2 + length;
    }
  }
  throw new Error('pictures have to be PNG, JPEG, or GIF files');
}

/** By how many degrees a photo says it has to be turned, which PowerPoint does not do by itself. */
function turnOf(v, start, end) {
  const little = v.getUint16(start) === 0x4949, dir = start + v.getUint32(start + 4, little);
  if (dir + 2 > end) return 0;
  for (let i = 0; i < v.getUint16(dir, little); i++) {
    const at = dir + 2 + i * 12;
    if (at + 12 > end) break;
    if (v.getUint16(at, little) === 0x0112) return { 3: 180, 6: 90, 8: 270 }[v.getUint16(at + 8, little)] ?? 0;
  }
  return 0;
}

const within = (box, w, h) => { const s = Math.min(box.w / w, box.h / h); return { x: box.x + (box.w - w * s) / 2, y: box.y + (box.h - h * s) / 2, w: w * s, h: h * s }; };
const phXml = (ph) => (ph ? `<p:ph${ph.type === 'obj' ? '' : ` type="${ph.type}"`}${ph.idx === '0' ? '' : ` idx="${esc(ph.idx)}"`}/>` : '');

function pictureXml(zip, path, id, room, { bytes, alt }) {
  const p = readPicture(bytes);
  const same = Object.keys(zip.parts).find((n) => n.startsWith('ppt/media/') && n.endsWith(`.${p.extension}`) && zip.parts[n].length === bytes.length && zip.parts[n].every((b, i) => b === bytes[i]));
  const part = same ?? free(zip, 'ppt/media/image', p.extension);
  zip.parts[part] = bytes;
  addExtension(zip, p.extension, p.type);
  // A turned picture is placed as it lies in the file, around the same middle.
  const side = p.turn === 90 || p.turn === 270, seen = within(room.box, (side ? p.h : p.w) || 1, (side ? p.w : p.h) || 1);
  const box = side ? { x: seen.x + (seen.w - seen.h) / 2, y: seen.y + (seen.h - seen.w) / 2, w: seen.h, h: seen.w } : seen;
  return `<p:pic><p:nvPicPr><p:cNvPr id="${id}" name="Picture ${id}" descr="${esc(alt ?? '')}"/><p:cNvPicPr><a:picLocks noChangeAspect="1"/></p:cNvPicPr><p:nvPr>${phXml(room.ph)}</p:nvPr></p:nvPicPr><p:blipFill><a:blip r:embed="${addRel(zip, path, 'image', part)}"/><a:stretch><a:fillRect/></a:stretch></p:blipFill><p:spPr>${p.turn ? xfrm(box).replace('<a:xfrm>', `<a:xfrm rot="${p.turn * 60000}">`) : xfrm(box)}<a:prstGeom prst="rect"><a:avLst/></a:prstGeom></p:spPr></p:pic>`;
}

const frame = (id, name, room, box, uri, inner) => `<p:graphicFrame><p:nvGraphicFramePr><p:cNvPr id="${id}" name="${name} ${id}"/><p:cNvGraphicFramePr><a:graphicFrameLocks noGrp="1"/></p:cNvGraphicFramePr><p:nvPr>${phXml(room.ph)}</p:nvPr></p:nvGraphicFramePr>${xfrm(box, 'p')}<a:graphic><a:graphicData uri="${uri}">${inner}</a:graphicData></a:graphic></p:graphicFrame>`;

function chartFrame(zip, path, id, room, chart) {
  const part = free(zip, 'ppt/charts/chart', 'xml'), book = free(zip, 'ppt/embeddings/Microsoft_Excel_Sheet', 'xlsx');
  zip.set(part, chartXml(chart));
  zip.parts[book] = chartBook(chart);
  addType(zip, part, 'application/vnd.openxmlformats-officedocument.drawingml.chart+xml');
  addExtension(zip, 'xlsx', 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet');
  addRel(zip, part, 'package', book); // rId1, which the chart names
  return frame(id, 'Chart', room, room.box, 'http://schemas.openxmlformats.org/drawingml/2006/chart', `<c:chart xmlns:c="http://schemas.openxmlformats.org/drawingml/2006/chart" r:id="${addRel(zip, path, 'chart', part)}"/>`);
}

function tableFrame(zip, path, id, room, rows, on) {
  const cells = rows.map((r) => r.map((c) => line(c ?? ''))), count = Math.max(...rows.map((r) => r.length));
  const wide = Array.from({ length: count }, (_, i) => Math.min(30, Math.max(4, ...cells.map((r) => letters(plain(r[i] ?? []))))));
  const total = wide.reduce((a, b) => a + b, 0), widths = wide.map((w) => Math.floor((room.box.w * w) / total));
  const numeric = widths.map((_, i) => i > 0 && rows.length > 1 && rows.slice(1).every((r) => /^[-+−]?[\p{Sc}]?\s?[\d.,\s]+\s?[%\p{Sc}]?$/u.test(String(r[i] ?? '').trim())));
  let size = 18, heights;
  for (; ; size--) {
    heights = cells.map((r) => Math.max(...widths.map((w, i) => linesOf(plain(r[i] ?? []), size, w / 12700 - 14.4))) * size * 1.2 + size * 0.9);
    if (heights.reduce((a, b) => a + b, 0) * 12700 <= room.box.h || size === 10) break;
  }
  const edge = (tag, look) => `<a:${tag} w="${look ? 9525 : 0}">${look ? '<a:solidFill><a:schemeClr val="tx1"><a:alpha val="25000"/></a:schemeClr></a:solidFill>' : '<a:noFill/>'}</a:${tag}>`;
  const cell = (runs, r, c) => `<a:tc><a:txBody><a:bodyPr/><a:lstStyle/><a:p><a:pPr algn="${numeric[c] ? 'r' : 'l'}"/>${runsXml(zip, path, runs, { size: size * 100, color: r ? 'tx1' : on, bold: !r })}${runs.length ? '' : `<a:endParaRPr lang="en-US" sz="${size * 100}"/>`}</a:p></a:txBody><a:tcPr anchor="ctr">${edge('lnL')}${edge('lnR')}${edge('lnT')}${edge('lnB', r > 0)}${r ? '<a:noFill/>' : '<a:solidFill><a:schemeClr val="accent1"/></a:solidFill>'}</a:tcPr></a:tc>`;
  const tall = heights.map((h) => Math.round(h * 12700)), height = tall.reduce((a, b) => a + b, 0);
  const xml = `<a:tbl><a:tblPr firstRow="1"/><a:tblGrid>${widths.map((w) => `<a:gridCol w="${w}"/>`).join('')}</a:tblGrid>${cells.map((r, i) => `<a:tr h="${tall[i]}">${widths.map((_, c) => cell(r[c] ?? [], i, c)).join('')}</a:tr>`).join('')}</a:tbl>`;
  return { over: height > room.box.h * 1.02, xml: frame(id, 'Table', room, { ...room.box, w: widths.reduce((a, b) => a + b, 0), h: height }, 'http://schemas.openxmlformats.org/drawingml/2006/table', xml) };
}

// ---- Colors ----

const HEX = /^#?([0-9a-f]{6})$/i;
const parts = (hex) => [0, 2, 4].map((i) => parseInt(hex.slice(i, i + 2), 16));
const mix = (a, b, share) => parts(a).map((v, i) => Math.round(v * share + parts(b)[i] * (1 - share)).toString(16).padStart(2, '0')).join('').toUpperCase();
const light = (hex) => { const [r, g, b] = parts(hex).map((v) => (v / 255 <= 0.04045 ? v / 255 / 12.92 : ((v / 255 + 0.055) / 1.055) ** 2.4)); return 0.2126 * r + 0.7152 * g + 0.0722 * b; };
const themeOf = (zip, layout) => related(zip, layout.master, 'theme');

function themeColor(zip, theme, name) {
  const c = theme && els(zip.xml(theme), name)[0], v = c && kids(c)[0];
  return HEX.exec(v?.getAttribute('val') ?? '')?.[1] ?? HEX.exec(v?.getAttribute('lastClr') ?? '')?.[1];
}

/** The theme color for text that stands on the accent color. */
function onAccent(zip, theme) {
  const [accent, dark, bright] = ['accent1', 'dk1', 'lt1'].map((n) => light(themeColor(zip, theme, n) ?? { accent1: '3366E0', dk1: '000000', lt1: 'FFFFFF' }[n]));
  const contrast = (a, b) => (Math.max(a, b) + 0.05) / (Math.min(a, b) + 0.05);
  return contrast(accent, bright) >= 3 || contrast(accent, bright) >= contrast(accent, dark) ? 'lt1' : 'dk1';
}

/** Changes the colors and font of the theme, which everything that follows the theme takes over. */
function restyle(zip, { accent, style, font }) {
  const hex = accent && HEX.exec(accent)?.[1];
  if (accent && !hex) throw new Error('accent has to be a color such as #2A7F62');
  if (style && !['light', 'dark'].includes(style)) throw new Error('style is light or dark');
  for (const { path: master } of [...zip.rels(PRES).values()].filter((r) => r.type === 'slideMaster')) {
    const theme = related(zip, master, 'theme');
    if (hex && theme) {
      const set = (name, v) => { const c = els(zip.xml(theme), name)[0]; if (c) { while (c.firstChild) c.removeChild(c.firstChild); c.appendChild(make(c, 'srgbClr', { val: v.toUpperCase() })); } };
      set('accent1', hex);
      set('lt2', mix(hex, 'FFFFFF', 0.1));
      set('dk2', mix(hex, '14171D', 0.2));
      set('hlink', hex);
      zip.touch(theme);
    }
    if (font && theme) {
      for (const f of ['majorFont', 'minorFont']) { const latin = els(zip.xml(theme), f)[0]; if (latin) kid(latin, 'latin').setAttribute('typeface', String(font)); }
      zip.touch(theme);
    }
    if (style) {
      const map = kid(zip.xml(master).documentElement, 'clrMap'), d = style === 'dark';
      for (const [k, v] of Object.entries({ bg1: d ? 'dk1' : 'lt1', tx1: d ? 'lt1' : 'dk1', bg2: d ? 'dk2' : 'lt2', tx2: d ? 'lt2' : 'dk2' })) map.setAttribute(k, v);
      zip.touch(master);
    }
    if (hex && theme) recolor(zip, master, onAccent(zip, theme));
  }
}

/** Text on the accent color stays readable after that color has changed. */
function recolor(zip, master, on) {
  const isAccent = (fill) => fill && kid(fill, 'schemeClr')?.getAttribute('val') === 'accent1';
  const paint = (node) => { for (const c of els(node, 'schemeClr')) if (['lt1', 'dk1'].includes(c.getAttribute('val'))) c.setAttribute('val', on); };
  const layouts = [...zip.rels(master).values()].filter((r) => r.type === 'slideLayout' && zip.has(r.path)).map((r) => r.path);
  for (const l of layouts) {
    const bg = els(zip.xml(l), 'bgPr')[0];
    if (bg && isAccent(kid(bg, 'solidFill'))) { paint(shapeTree(zip, l)); zip.touch(l); }
  }
  for (const s of slidePaths(zip).filter((p) => layouts.includes(related(zip, p, 'slideLayout')))) {
    for (const tc of els(zip.xml(s), 'tc')) if (isAccent(kid(kid(tc, 'tcPr') ?? tc, 'solidFill'))) { paint(kid(tc, 'txBody')); zip.touch(s); }
  }
}

// ---- Slides ----

const CONTENT = ['title', 'subtitle', 'text', 'right', 'image', 'chart', 'table', 'layout'];
const LAYOUT_NAMES = ['title', 'section', 'content'];

function kindOf(s, opening) {
  if (s.layout && !LAYOUT_NAMES.includes(s.layout)) throw new Error(`layout is one of ${LAYOUT_NAMES.join(', ')}; columns, pictures, and the like follow from what the slide holds`);
  const visuals = [s.image, s.chart, s.table].filter(Boolean).length, blocks = visuals + (s.text ? 1 : 0) + (s.right ? 1 : 0);
  if (blocks > 2) throw new Error('a slide has room for two of text, right, image, chart, and table; use one more slide');
  if (s.subtitle && blocks) throw new Error('subtitle is for title and section slides; put it into text');
  if (!blocks && !s.title) throw new Error('a slide needs a title or content');
  if (blocks) {
    if (s.layout && s.layout !== 'content') throw new Error(`a ${s.layout} slide holds only title and subtitle`);
    return blocks === 2 ? 'two' : !s.title && s.image ? 'blank' : 'content';
  }
  return s.layout === 'content' ? 'content' : s.layout ?? (opening ? 'title' : 'section');
}

/** Writes a slide. files holds the pictures by the path that the slide names. */
function writeSlide(zip, path, s, { layout, kind, files, numbered, label }, notes) {
  const size = slideSize(zip), shapes = [];
  let id = 2;
  zip.set(relsPath(path), `${HEAD}<Relationships xmlns="${PKG_REL}"/>`);
  addRel(zip, path, 'slideLayout', layout.path);
  const box = (room, name, list) => {
    const { scale, over } = fitting(list, room.sizes, room.box);
    if (over) notes.push(`${label}: there is too much text in ${name}; shorten it or split the slide.`);
    const own = room.ph && !room.moved ? '' : xfrm(room.box);
    shapes.push(`<p:sp><p:nvSpPr><p:cNvPr id="${id}" name="${name[0].toUpperCase()}${name.slice(1)} ${id++}"/><p:cNvSpPr${room.ph ? '><a:spLocks noGrp="1"/></p:cNvSpPr>' : ' txBox="1"/>'}<p:nvPr>${phXml(room.ph)}</p:nvPr></p:nvSpPr><p:spPr>${own}${room.ph ? '' : '<a:prstGeom prst="rect"><a:avLst/></a:prstGeom>'}</p:spPr><p:txBody>${autofit(scale)}<a:lstStyle/>${name === 'title' ? `<a:p>${runsXml(zip, path, list[0].runs)}</a:p>` : paragraphsXml(zip, path, list)}</p:txBody></p:sp>`);
  };
  if (s.title) box(layout.title ?? { box: { x: size.w * 0.056, y: size.h * 0.06, w: size.w * 0.888, h: size.h * 0.14 }, sizes: [32] }, 'title', [{ level: 0, sign: '', runs: line(s.title) }]);
  if (s.subtitle) {
    const place = layout.subtitle ?? layout.content[0] ?? rooms(layout, 1, size)[0];
    box(place, 'subtitle', [{ level: 0, sign: '', runs: line(s.subtitle) }]);
  }
  const blocks = ['text', 'image', 'chart', 'table', 'right'].filter((k) => s[k]);
  const places = kind === 'blank' ? [{ box: { x: 0, y: 0, ...size } }] : rooms(layout, blocks.length, size);
  // A layout with one place gives half of it to each of two blocks, which then have to say where they are.
  const halved = blocks.length > layout.content.length;
  blocks.forEach((k, i) => {
    const room = { ...places[i], moved: halved };
    if (k === 'text' || k === 'right') box(room, k, paragraphs(s[k]));
    else if (k === 'image') shapes.push(pictureXml(zip, path, id++, room, { bytes: files.get(s.image), alt: s.image_alt }));
    else if (k === 'chart') shapes.push(chartFrame(zip, path, id++, room, s.chart));
    else {
      const t = tableFrame(zip, path, id++, room, s.table, onAccent(zip, themeOf(zip, layout)));
      if (t.over) notes.push(`${label}: the table is too long for the slide; split it.`);
      shapes.push(t.xml);
    }
  });
  if (numbered && layout.number) shapes.push(`<p:sp><p:nvSpPr><p:cNvPr id="${id}" name="Slide Number ${id}"/><p:cNvSpPr><a:spLocks noGrp="1"/></p:cNvSpPr><p:nvPr><p:ph type="sldNum" sz="quarter" idx="${esc(layout.number.ph.idx)}"/></p:nvPr></p:nvSpPr><p:spPr/><p:txBody><a:bodyPr/><a:lstStyle/><a:p><a:fld id="{B6F15528-21DE-4FAA-801E-634DDDAF4B2B}" type="slidenum"><a:rPr lang="en-US"/><a:t>‹#›</a:t></a:fld><a:endParaRPr lang="en-US"/></a:p></p:txBody></p:sp>`);
  zip.set(path, `${HEAD}<p:sld ${ROOT}><p:cSld><p:spTree>${GROUP}${shapes.join('')}</p:spTree></p:cSld><p:clrMapOvr><a:masterClrMapping/></p:clrMapOvr></p:sld>`);
  addType(zip, path, `${TYPE}.slide+xml`);
}

const presEl = (zip, name) => kid(zip.xml(PRES).documentElement, name);

/** The list of slides, which a presentation without slides may lack. */
function slideList(zip) {
  let list = presEl(zip, 'sldIdLst');
  if (!list) {
    const root = zip.xml(PRES).documentElement;
    list = make(root, 'sldIdLst');
    root.insertBefore(list, kids(root).find((k) => !['sldMasterIdLst', 'notesMasterIdLst', 'handoutMasterIdLst'].includes(k.localName)) ?? null);
  }
  zip.touch(PRES);
  return list;
}

function setNotes(zip, slide, notes) {
  const old = related(zip, slide, 'notesSlide');
  if (old && notes) {
    const body = kids(shapeTree(zip, old), 'sp').find((s) => placeholder(s)?.type === 'body'), txt = body && kid(body, 'txBody');
    if (txt) {
      for (const p of kids(txt, 'p')) txt.removeChild(p);
      for (const p of kids(parse(`<x xmlns:a="${NS_A}">${notesXml(notes)}</x>`).documentElement)) txt.appendChild(txt.ownerDocument.importNode(p, true));
      zip.touch(old);
      return;
    }
  }
  if (old) {
    for (const [id, r] of zip.rels(slide)) if (r.type === 'notesSlide') dropRel(zip, slide, id);
    sweep(zip, [old, ...reachable(zip, old)]);
  }
  if (!notes) return;
  const path = free(zip, 'ppt/notesSlides/notesSlide', 'xml');
  zip.set(path, notesSlide(notesXml(notes)));
  addType(zip, path, `${TYPE}.notesSlide+xml`);
  addRel(zip, path, 'notesMaster', ensureNotesMaster(zip));
  addRel(zip, path, 'slide', slide);
  addRel(zip, slide, 'notesSlide', path);
}
const notesXml = (notes) => String(notes).split('\n').map((l) => `<a:p>${l ? `<a:r><a:rPr lang="en-US"/><a:t>${esc(l)}</a:t></a:r>` : '<a:endParaRPr lang="en-US"/>'}</a:p>`).join('');

function ensureNotesMaster(zip) {
  const has = related(zip, PRES, 'notesMaster');
  if (has) return has;
  const path = free(zip, 'ppt/notesMasters/notesMaster', 'xml'), theme = free(zip, 'ppt/theme/theme', 'xml');
  zip.set(path, notesMaster());
  zip.set(theme, themeXml());
  addType(zip, path, `${TYPE}.notesMaster+xml`);
  addType(zip, theme, THEME_TYPE);
  addRel(zip, path, 'theme', theme);
  const root = zip.xml(PRES).documentElement, list = make(root, 'notesMasterIdLst'), entry = make(root, 'notesMasterId');
  entry.setAttributeNS(REL, 'r:id', addRel(zip, PRES, 'notesMaster', path));
  list.appendChild(entry);
  root.insertBefore(list, presEl(zip, 'sldMasterIdLst').nextSibling);
  zip.touch(PRES);
  return path;
}

/** Sections name each slide once more, by its number in the file. */
const sectionEntries = (zip) => els(zip.xml(PRES), 'sldId').filter((e) => e.namespaceURI !== NS_P);

function deleteSlide(zip, entry) {
  const rid = entry.getAttribute('r:id'), path = zip.rels(PRES).get(rid).path, parts = [path, ...reachable(zip, path)];
  for (const e of sectionEntries(zip)) if (e.getAttribute('id') === entry.getAttribute('id')) e.parentNode.removeChild(e);
  entry.parentNode.removeChild(entry);
  dropRel(zip, PRES, rid);
  // Shows that the user picked slides for, and links from other slides.
  for (const s of els(zip.xml(PRES), 'sld')) if (s.getAttribute('r:id') === rid) s.parentNode.removeChild(s);
  for (const other of slidePaths(zip)) {
    for (const [id, r] of zip.rels(other)) {
      if (r.type !== 'slide' || r.path !== path) continue;
      for (const l of [...els(zip.xml(other), 'hlinkClick'), ...els(zip.xml(other), 'hlinkHover')]) if (l.getAttribute('r:id') === id) l.parentNode.removeChild(l);
      zip.touch(other);
      dropRel(zip, other, id);
    }
  }
  zip.touch(PRES);
  sweep(zip, parts);
}

const titleOf = (zip, path) => {
  const t = kids(shapeTree(zip, path), 'sp').find((s) => ['title', 'ctrTitle'].includes(placeholder(s)?.type));
  return (t ? els(t, 'p').map(paragraphText).join(' ') : '').trim() || '(no title)';
};

/**
 * Creates a deck, or changes one. files holds the bytes of the pictures by path. Slide numbers in a request are those
 * from before the change.
 */
export function editSlides(old, { slides = [], at, replace = [], delete: gone, order, accent, style, font }, files = new Map()) {
  const zip = openDeck(old ?? newDeck()), log = [], notes = [];
  const entries = kids(slideList(zip), 'sldId'), rels = zip.rels(PRES);
  const paths = entries.map((e) => rels.get(e.getAttribute('r:id'))?.path), count = entries.length;
  const slideAt = (n, what) => { if (!Number.isInteger(n) || n < 1 || n > count) throw new Error(`${what} ${n} is not a slide of this presentation, which has ${count}`); return n - 1; };
  if (!old && !slides.some((s) => !s.number)) throw new Error('a new presentation needs slides');
  if (order && (slides.length || gone)) throw new Error('order goes by itself: first add or delete slides, then order them');
  const removed = gone ? [...new Set(pageList(gone, count))] : [];
  const changing = slides.filter((s) => s.number !== undefined), adding = slides.filter((s) => s.number === undefined);
  for (const s of changing) if (removed.includes(slideAt(s.number, 'number'))) throw new Error(`slide ${s.number} is both changed and deleted`);
  if (new Set(changing.map((s) => s.number)).size < changing.length) throw new Error('each slide can be changed once at a time');
  if (gone && removed.length === count && !adding.length) throw new Error('a presentation needs at least one slide');

  if (accent || style || font) { restyle(zip, { accent, style, font }); if (old) log.push({ after: `Look: ${[accent, style, font].filter(Boolean).join(', ')}` }); }
  for (const r of replace) {
    const on = r.slide === undefined ? paths : [paths[slideAt(r.slide, 'slide')]];
    const n = replaceText(zip, on.flatMap((p) => [p, related(zip, p, 'notesSlide')]).filter(Boolean), r.find, r.replace ?? '', 'presentation');
    log.push({ before: r.find, after: `${r.replace || '(removed)'}${n > 1 ? `  (${n} times)` : ''}` });
  }

  for (const s of slides) if (s.chart) checkChart(s.chart);
  const near = count ? related(zip, related(zip, paths[count - 1], 'slideLayout'), 'slideMaster') : undefined;
  const layouts = layoutsOf(zip, near);
  const numbered = !count || paths.some((p) => kids(shapeTree(zip, p), 'sp').some((x) => placeholder(x)?.type === 'sldNum'));
  const put = (path, s, label, opening) => {
    const kind = kindOf(s, opening), current = related(zip, path, 'slideLayout');
    const same = current && KINDS[kind][0] === zip.xml(current).documentElement.getAttribute('type') && layouts.find((l) => l.path === current);
    writeSlide(zip, path, s, { layout: same || pickLayout(layouts, kind), kind, files, numbered: numbered && !['title', 'section', 'blank'].includes(kind), label }, notes);
  };
  for (const s of changing) {
    const path = paths[s.number - 1], label = `Slide ${s.number}`;
    if (CONTENT.some((k) => s[k] !== undefined)) {
      const before = titleOf(zip, path), said = s.notes ?? notesOf(zip, path), parts = reachable(zip, path);
      setNotes(zip, path, '');
      put(path, s, label, s.number === 1);
      sweep(zip, parts);
      setNotes(zip, path, said);
      log.push({ before: `${label}: ${before}`, after: `${label}: ${titleOf(zip, path)}` });
    } else if (s.notes !== undefined) {
      setNotes(zip, path, s.notes);
      log.push({ after: `${label}: speaker notes` });
    } else throw new Error(`nothing is given for slide ${s.number}`);
  }

  if (at !== undefined && (!Number.isInteger(at) || at < 1 || at > count + 1)) throw new Error(`at has to be from 1 to ${count + 1}`);
  const list = slideList(zip), next = at === undefined ? undefined : entries[at - 1];
  let before = entries[(at ?? count + 1) - 2];
  adding.forEach((s, i) => {
    const path = free(zip, 'ppt/slides/slide', 'xml'), number = (at ?? count + 1) + i;
    put(path, s, `New slide ${number}`, !count && i === 0);
    if (s.notes) setNotes(zip, path, s.notes);
    const id = Math.max(255, ...kids(list, 'sldId').map((e) => Number(e.getAttribute('id')))) + 1;
    const entry = make(list, 'sldId', { id });
    entry.setAttributeNS(REL, 'r:id', addRel(zip, PRES, 'slide', path));
    list.insertBefore(entry, next ?? null);
    const beside = sectionEntries(zip).find((e) => e.getAttribute('id') === (before ?? next)?.getAttribute('id'));
    if (beside) beside.parentNode.insertBefore(make(beside, 'sldId', { id }), before ? beside.nextSibling : beside);
    before = entry;
    log.push({ after: `Slide ${number}: ${s.title ? titleOf(zip, path) : '(no title)'}` });
  });
  for (const i of removed) { log.push({ before: `Slide ${i + 1}: ${titleOf(zip, paths[i])}` }); deleteSlide(zip, entries[i]); }

  if (order) {
    if (order.length !== count || new Set(order).size !== count) throw new Error(`order has to name each of the ${count} slides once`);
    const want = order.map((n) => entries[slideAt(n, 'order:')]);
    for (const e of want) list.appendChild(e);
    // Sections cover runs of slides, so after a new order they would lie about them.
    for (const l of els(zip.xml(PRES), 'sectionLst')) { const ext = l.parentNode; ext.parentNode.removeChild(ext); }
    for (const l of kids(zip.xml(PRES).documentElement, 'extLst')) if (!kids(l).length) l.parentNode.removeChild(l);
    log.push({ after: `Order: ${order.join(', ')}` });
  }
  return { bytes: zip.bytes(), log, notes, count: slidePaths(zip).length };
}
