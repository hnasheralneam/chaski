// Reads, edits, and creates OpenDocument files (.odt, .ods, .odp, and their templates .ott, .ots, .otp) directly
// via XML inside their ZIP package — no LibreOffice required. Untouched parts stay byte-for-byte the same.
import { marked } from 'marked';
import { strFromU8, strToU8, zipSync } from 'fflate';
import { XMLSerializer } from '@xmldom/xmldom';
import { cellName, parseCell } from './cells.mjs';
import { Package, els, kid, kids, parse, text } from './zip.mjs';
import { unescape } from './word.mjs';

export const ODF_MIME = {
  odt: 'application/vnd.oasis.opendocument.text',
  ott: 'application/vnd.oasis.opendocument.text-template',
  ods: 'application/vnd.oasis.opendocument.spreadsheet',
  ots: 'application/vnd.oasis.opendocument.spreadsheet-template',
  odp: 'application/vnd.oasis.opendocument.presentation',
  otp: 'application/vnd.oasis.opendocument.presentation-template',
  odg: 'application/vnd.oasis.opendocument.graphics',
  odf: 'application/vnd.oasis.opendocument.formula',
};

const NS = {
  office: 'urn:oasis:names:tc:opendocument:xmlns:office:1.0',
  text: 'urn:oasis:names:tc:opendocument:xmlns:text:1.0',
  table: 'urn:oasis:names:tc:opendocument:xmlns:table:1.0',
  draw: 'urn:oasis:names:tc:opendocument:xmlns:drawing:1.0',
  presentation: 'urn:oasis:names:tc:opendocument:xmlns:presentation:1.0',
  style: 'urn:oasis:names:tc:opendocument:xmlns:style:1.0',
  fo: 'urn:oasis:names:tc:opendocument:xmlns:xsl-fo-compatible:1.0',
  svg: 'urn:oasis:names:tc:opendocument:xmlns:svg-compatible:1.0',
  xlink: 'http://www.w3.org/1999/xlink',
  manifest: 'urn:oasis:names:tc:opendocument:xmlns:manifest:1.0',
  number: 'urn:oasis:names:tc:opendocument:xmlns:datastyle:1.0',
  of: 'urn:oasis:names:tc:opendocument:xmlns:of:1.2',
  meta: 'urn:oasis:names:tc:opendocument:xmlns:meta:1.0',
  dc: 'http://purl.org/dc/elements/1.1/',
};

const HEAD = '<?xml version="1.0" encoding="UTF-8"?>\n';

const CONTENT_NS =
  `xmlns:office="${NS.office}" xmlns:style="${NS.style}" xmlns:text="${NS.text}" ` +
  `xmlns:table="${NS.table}" xmlns:draw="${NS.draw}" xmlns:fo="${NS.fo}" ` +
  `xmlns:xlink="${NS.xlink}" xmlns:dc="${NS.dc}" xmlns:meta="${NS.meta}" ` +
  `xmlns:number="${NS.number}" xmlns:svg="${NS.svg}" ` +
  `xmlns:presentation="${NS.presentation}" xmlns:of="${NS.of}"`;

const xmlEsc = (s) => String(s).replace(/[&<>"]/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' })[c]);
const attr = (el, nsKey, name) => el.getAttributeNS(NS[nsKey], name) || el.getAttribute(`${nsKey}:${name}`) || '';
const setAttr = (el, nsKey, name, val) => el.setAttributeNS(NS[nsKey], `${nsKey}:${name}`, String(val));
const delAttr = (el, nsKey, name) => { el.removeAttributeNS(NS[nsKey], name); el.removeAttribute(`${nsKey}:${name}`); };
const mk = (doc, nsKey, name, attrs = {}, body) => {
  const el = doc.createElementNS(NS[nsKey], `${nsKey}:${name}`);
  for (const [k, v] of Object.entries(attrs)) {
    const colon = k.indexOf(':');
    if (colon > 0 && NS[k.slice(0, colon)]) setAttr(el, k.slice(0, colon), k.slice(colon + 1), v);
    else el.setAttribute(k, String(v));
  }
  if (body !== undefined) el.appendChild(doc.createTextNode(String(body)));
  return el;
};

/** Opens an ODF ZIP package and validates that it contains content.xml. */
export function openOdf(bytes) {
  const zip = new Package(bytes);
  if (!zip.has('content.xml')) throw new Error('this is not a valid OpenDocument file (missing content.xml)');
  const mime = zip.has('mimetype') ? strFromU8(zip.parts.mimetype).trim() : '';
  return { zip, mime };
}

/** Saves an ODF ZIP package with an uncompressed mimetype entry first, per the ODF packaging spec. */
function saveOdf(zip, fallbackMime) {
  for (const [path, { doc, changed }] of zip.docs) {
    if (changed) zip.parts[path] = strToU8(new XMLSerializer().serializeToString(doc));
  }
  const mimeBytes = zip.parts.mimetype ?? strToU8(fallbackMime);
  const out = {};
  out.mimetype = [mimeBytes, { level: 0 }];
  for (const [path, data] of Object.entries(zip.parts)) {
    if (path === 'mimetype') continue;
    out[path] = data;
  }
  return zipSync(out, { level: 6 });
}

function makeOdfPackage(mime, contentXml, stylesXml, extraFiles = {}) {
  const extraEntries = Object.keys(extraFiles).map((p) => {
    const ext = p.split('.').pop().toLowerCase();
    const media = { png: 'image/png', jpg: 'image/jpeg', jpeg: 'image/jpeg', gif: 'image/gif', svg: 'image/svg+xml' }[ext] ?? 'application/octet-stream';
    return `<manifest:file-entry manifest:full-path="${xmlEsc(p)}" manifest:media-type="${media}"/>`;
  }).join('');
  const manifest = `${HEAD}<manifest:manifest xmlns:manifest="${NS.manifest}" manifest:version="1.2">` +
    `<manifest:file-entry manifest:full-path="/" manifest:version="1.2" manifest:media-type="${mime}"/>` +
    `<manifest:file-entry manifest:full-path="content.xml" manifest:media-type="text/xml"/>` +
    `<manifest:file-entry manifest:full-path="styles.xml" manifest:media-type="text/xml"/>` +
    `<manifest:file-entry manifest:full-path="meta.xml" manifest:media-type="text/xml"/>` +
    `${extraEntries}</manifest:manifest>`;
  const meta = `${HEAD}<office:document-meta xmlns:office="${NS.office}" xmlns:meta="${NS.meta}" xmlns:dc="${NS.dc}" office:version="1.2"><office:meta><meta:generator>Chaski Office</meta:generator></office:meta></office:document-meta>`;
  const entries = {
    mimetype: [strToU8(mime), { level: 0 }],
    'META-INF/manifest.xml': strToU8(manifest),
    'meta.xml': strToU8(meta),
    'styles.xml': strToU8(stylesXml),
    'content.xml': strToU8(contentXml),
  };
  for (const [p, data] of Object.entries(extraFiles)) {
    entries[p] = typeof data === 'string' ? strToU8(data) : data;
  }
  return zipSync(entries, { level: 6 });
}

function addManifestEntry(zip, path, mediaType) {
  if (!zip.has('META-INF/manifest.xml')) return;
  const doc = zip.xml('META-INF/manifest.xml');
  if (els(doc, 'file-entry').some((e) => attr(e, 'manifest', 'full-path') === path)) return;
  doc.documentElement.appendChild(mk(doc, 'manifest', 'file-entry', {
    'manifest:full-path': path,
    'manifest:media-type': mediaType,
  }));
  zip.touch('META-INF/manifest.xml');
}

/** Ensures `<office:automatic-styles>` exists in content.xml and returns it. */
function autoStyles(doc) {
  let node = kid(doc.documentElement, 'automatic-styles');
  if (!node) {
    const body = kid(doc.documentElement, 'body');
    node = mk(doc, 'office', 'automatic-styles');
    body ? doc.documentElement.insertBefore(node, body) : doc.documentElement.appendChild(node);
  }
  return node;
}

/** Extracts text from an ODF paragraph/heading node, honoring `<text:s>`, `<text:tab>`, and `<text:line-break>`. */
function odfParagraphText(node) {
  let out = '';
  const walk = (n) => {
    for (const c of Array.from(n.childNodes)) {
      if (c.nodeType === 3) out += c.nodeValue ?? '';
      else if (c.nodeType === 1) {
        if (c.localName === 's') out += ' '.repeat(Math.max(1, Number(attr(c, 'text', 'c')) || 1));
        else if (c.localName === 'tab') out += '\t';
        else if (c.localName === 'line-break') out += '\n';
        else if (c.localName === 'note' || c.localName === 'annotation') continue;
        else walk(c);
      }
    }
  };
  walk(node);
  return out;
}

/** Collects text nodes belonging directly to a paragraph/heading (not nested frames/notes). */
function ownTextNodes(p) {
  const out = [];
  const walk = (n) => {
    for (const c of Array.from(n.childNodes)) {
      if (c.nodeType === 3) out.push(c);
      else if (c.nodeType === 1) {
        if (['frame', 'note', 'annotation', 'p', 'h'].includes(c.localName)) continue;
        walk(c);
      }
    }
  };
  walk(p);
  return out;
}

/** Replaces text across paragraphs/headings in the given XML parts while preserving inline styles. */
function replaceInOdfParts(zip, paths, find, replace, what) {
  if (!find) throw new Error('find is empty');
  let count = 0;
  for (const path of paths) {
    if (!zip.has(path)) continue;
    const doc = zip.xml(path);
    let found = false;
    const paras = [...els(doc, 'p'), ...els(doc, 'h')];
    for (const p of paras) {
      const nodes = ownTextNodes(p);
      if (!nodes.length) continue;
      const whole = nodes.map((n) => n.nodeValue ?? '').join('');
      const hits = [];
      for (let i = whole.indexOf(find); i >= 0; i = whole.indexOf(find, i + find.length)) hits.push(i);
      for (const start of hits.reverse()) {
        let at = 0, put = false;
        for (const n of nodes) {
          const s = n.nodeValue ?? '';
          const from = Math.max(0, start - at);
          const to = Math.min(s.length, start + find.length - at);
          at += s.length;
          if (from >= s.length || to <= 0) continue;
          n.nodeValue = s.slice(0, from) + (put ? '' : replace) + s.slice(to);
          put = true;
        }
        count++;
      }
      found ||= hits.length > 0;
    }
    if (found) zip.touch(path);
  }
  if (!count) throw new Error(`"${find}" is not in the ${what}, so nothing was changed. Text to find has to lie within one paragraph and match exactly.`);
  return count;
}

/** Renders inline Markdown tokens to ODF XML fragments (text:span / text:a / text:line-break). */
function inlineOdf(tokens = [], style = '') {
  const wrap = (inner, extraStyle) => extraStyle ? `<text:span text:style-name="${extraStyle}">${inner}</text:span>` : inner;
  return tokens.map((t) => {
    switch (t.type) {
      case 'strong': return wrap(inlineOdf(t.tokens, ''), 'T_Bold');
      case 'em': return wrap(inlineOdf(t.tokens, ''), 'T_Italic');
      case 'del': return wrap(inlineOdf(t.tokens, ''), 'T_Strike');
      case 'codespan': return `<text:span text:style-name="T_Code">${xmlEsc(unescape(t.text))}</text:span>`;
      case 'br': return '<text:line-break/>';
      case 'link': {
        const inner = inlineOdf(t.tokens, style);
        return /^(https?|mailto):/i.test(t.href)
          ? `<text:a xlink:type="simple" xlink:href="${xmlEsc(t.href)}">${inner}</text:a>`
          : inner;
      }
      default: {
        const s = t.tokens ? inlineOdf(t.tokens, style) : xmlEsc(unescape(t.text ?? t.raw ?? ''));
        return wrap(s, style);
      }
    }
  }).join('');
}

// =============================================================================
// ODT / OTT — OpenDocument Text
// =============================================================================

export function readOdt(bytes) {
  const { zip } = openOdf(bytes);
  const body = els(zip.xml('content.xml'), 'text')[0];
  if (!body) throw new Error('this is not an .odt text document');
  const lines = [];
  const walkList = (list, depth = 0) => {
    const indent = '  '.repeat(depth);
    for (const item of kids(list, 'list-item')) {
      for (const c of kids(item)) {
        if (c.localName === 'p' || c.localName === 'h') lines.push(`${indent}- ${odfParagraphText(c)}`);
        else if (c.localName === 'list') walkList(c, depth + 1);
      }
    }
  };
  const walkBlocks = (node) => {
    for (const c of kids(node)) {
      if (c.localName === 'h') {
        const lvl = Math.min(6, Math.max(1, Number(attr(c, 'text', 'outline-level')) || 1));
        lines.push(`${'#'.repeat(lvl)} ${odfParagraphText(c)}`);
      } else if (c.localName === 'p') {
        lines.push(odfParagraphText(c));
      } else if (c.localName === 'list') {
        walkList(c, 0);
      } else if (c.localName === 'table') {
        const rows = [];
        for (const row of els(c, 'table-row')) {
          const cells = [];
          for (const cell of kids(row, 'table-cell')) {
            const repeat = Math.min(50, Number(attr(cell, 'table', 'number-columns-repeated')) || 1);
            const cellText = kids(cell).filter((x) => x.localName === 'p' || x.localName === 'h').map(odfParagraphText).join(' ').replaceAll('|', '\\|');
            for (let i = 0; i < repeat; i++) cells.push(cellText);
          }
          // Trim trailing empty repeated cells.
          while (cells.length > 1 && cells[cells.length - 1] === '') cells.pop();
          rows.push(cells);
        }
        rows.forEach((cells, i) => {
          lines.push(`| ${cells.join(' | ')} |`);
          if (i === 0) lines.push(`|${' --- |'.repeat(cells.length)}`);
        });
      } else if (c.localName === 'section') {
        walkBlocks(c);
      }
    }
  };
  walkBlocks(body);
  return lines.join('\n');
}

export function replaceInOdt(bytes, replacements) {
  const { zip, mime } = openOdf(bytes);
  if (!els(zip.xml('content.xml'), 'text')[0]) throw new Error('this is not an .odt text document');
  const log = replacements.map(({ find, replace }) => ({
    find,
    replace,
    count: replaceInOdfParts(zip, ['content.xml', 'styles.xml'], find, replace, 'document'),
  }));
  return { bytes: saveOdf(zip, mime || ODF_MIME.odt), log };
}

export function odtFromMarkdown(markdown, template = false) {
  let tableCount = 0;
  const renderList = (t) => {
    const items = t.items.map((item) => {
      const inner = item.tokens.map((tok) => {
        if (tok.type === 'list') return renderList(tok);
        if (tok.type === 'text' || tok.type === 'paragraph') return `<text:p>${inlineOdf(tok.tokens ?? [tok])}</text:p>`;
        return '';
      }).join('');
      return `<text:list-item>${inner || '<text:p/>'}</text:list-item>`;
    }).join('');
    return `<text:list text:style-name="${t.ordered ? 'L_Num' : 'L_Bullet'}">${items}</text:list>`;
  };
  const renderBlocks = (tokens, pStyle = '') => tokens.map((t) => {
    switch (t.type) {
      case 'heading': {
        const lvl = Math.min(6, Math.max(1, t.depth));
        return `<text:h text:style-name="Heading_${lvl}" text:outline-level="${lvl}">${inlineOdf(t.tokens)}</text:h>`;
      }
      case 'paragraph': return `<text:p${pStyle ? ` text:style-name="${pStyle}"` : ''}>${inlineOdf(t.tokens)}</text:p>`;
      case 'text': return `<text:p${pStyle ? ` text:style-name="${pStyle}"` : ''}>${inlineOdf(t.tokens ?? [t])}</text:p>`;
      case 'blockquote': return renderBlocks(t.tokens, 'P_Quote');
      case 'code': return t.text.split('\n').map((l) => `<text:p text:style-name="P_Code">${xmlEsc(l)}</text:p>`).join('');
      case 'hr': return '<text:p text:style-name="P_HR"/>';
      case 'list': return renderList(t);
      case 'table': {
        const name = `Table${++tableCount}`;
        const cols = `<table:table-column table:number-columns-repeated="${t.header.length}"/>`;
        const rowXml = (cells, bold) => `<table:table-row>${cells.map((c) =>
          `<table:table-cell table:style-name="${bold ? 'TC_Head' : 'TC_Body'}" office:value-type="string"><text:p>${inlineOdf(c.tokens, bold ? 'T_Bold' : '')}</text:p></table:table-cell>`
        ).join('')}</table:table-row>`;
        return `<table:table table:name="${name}">${cols}<table:table-header-rows>${rowXml(t.header, true)}</table:table-header-rows>${t.rows.map((r) => rowXml(r, false)).join('')}</table:table><text:p/>`;
      }
      default: return '';
    }
  }).join('');

  const bodyXml = renderBlocks(marked.lexer(markdown));
  const auto =
    '<style:style style:name="T_Bold" style:family="text"><style:text-properties fo:font-weight="bold"/></style:style>' +
    '<style:style style:name="T_Italic" style:family="text"><style:text-properties fo:font-style="italic"/></style:style>' +
    '<style:style style:name="T_Strike" style:family="text"><style:text-properties style:text-line-through-style="solid"/></style:style>' +
    '<style:style style:name="T_Code" style:family="text"><style:text-properties style:font-name="Liberation Mono" fo:font-family="monospace"/></style:style>' +
    '<style:style style:name="P_Code" style:family="paragraph"><style:text-properties style:font-name="Liberation Mono" fo:font-family="monospace" fo:font-size="10pt"/></style:style>' +
    '<style:style style:name="P_Quote" style:family="paragraph"><style:paragraph-properties fo:margin-left="0.8cm" fo:border-left="2pt solid #888888" fo:padding-left="0.3cm"/></style:style>' +
    '<style:style style:name="P_HR" style:family="paragraph"><style:paragraph-properties fo:border-bottom="0.5pt solid #888888" fo:margin-bottom="0.3cm"/></style:style>' +
    '<style:style style:name="TC_Head" style:family="table-cell"><style:table-cell-properties fo:background-color="#f2f4f7" fo:padding="0.15cm" fo:border="0.5pt solid #cccccc"/></style:style>' +
    '<style:style style:name="TC_Body" style:family="table-cell"><style:table-cell-properties fo:padding="0.15cm" fo:border="0.5pt solid #cccccc"/></style:style>' +
    '<text:list-style style:name="L_Bullet"><text:list-level-style-bullet text:level="1" text:bullet-char="•"/></text:list-style>' +
    '<text:list-style style:name="L_Num"><text:list-level-style-number text:level="1" style:num-format="1" style:num-suffix="."/></text:list-style>';

  const styles = `${HEAD}<office:document-styles ${CONTENT_NS} office:version="1.2"><office:styles>` +
    '<style:default-style style:family="paragraph"><style:text-properties fo:font-size="11pt" style:font-name="Liberation Sans"/></style:default-style>' +
    '<style:style style:name="Heading_1" style:family="paragraph" style:default-outline-level="1"><style:paragraph-properties fo:margin-top="0.5cm" fo:margin-bottom="0.2cm"/><style:text-properties fo:font-size="20pt" fo:font-weight="bold"/></style:style>' +
    '<style:style style:name="Heading_2" style:family="paragraph" style:default-outline-level="2"><style:paragraph-properties fo:margin-top="0.4cm" fo:margin-bottom="0.15cm"/><style:text-properties fo:font-size="16pt" fo:font-weight="bold"/></style:style>' +
    '<style:style style:name="Heading_3" style:family="paragraph" style:default-outline-level="3"><style:paragraph-properties fo:margin-top="0.3cm" fo:margin-bottom="0.1cm"/><style:text-properties fo:font-size="13pt" fo:font-weight="bold"/></style:style>' +
    '<style:style style:name="Heading_4" style:family="paragraph" style:default-outline-level="4"><style:text-properties fo:font-size="11pt" fo:font-weight="bold"/></style:style>' +
    '<style:style style:name="Heading_5" style:family="paragraph" style:default-outline-level="5"><style:text-properties fo:font-size="10.5pt" fo:font-weight="bold"/></style:style>' +
    '<style:style style:name="Heading_6" style:family="paragraph" style:default-outline-level="6"><style:text-properties fo:font-size="10pt" fo:font-weight="bold" fo:font-style="italic"/></style:style>' +
    '</office:styles><office:automatic-styles>' +
    '<style:page-layout style:name="pm1"><style:page-layout-properties fo:page-width="21cm" fo:page-height="29.7cm" fo:margin-top="2cm" fo:margin-bottom="2cm" fo:margin-left="2cm" fo:margin-right="2cm"/></style:page-layout>' +
    '</office:automatic-styles><office:master-styles><style:master-page style:name="Standard" style:page-layout-name="pm1"/></office:master-styles></office:document-styles>';

  const content = `${HEAD}<office:document-content ${CONTENT_NS} office:version="1.2">` +
    `<office:automatic-styles>${auto}</office:automatic-styles>` +
    `<office:body><office:text>${bodyXml}</office:text></office:body></office:document-content>`;

  return makeOdfPackage(template ? ODF_MIME.ott : ODF_MIME.odt, content, styles);
}

// =============================================================================
// ODS / OTS — OpenDocument Spreadsheet
// =============================================================================

function checkOdsSheetName(name, taken) {
  if (typeof name !== 'string' || !name.trim() || name.length > 31 || /[\\/?*[\]:']/.test(name)) {
    throw new Error(`"${name}" cannot be a sheet name: use up to 31 characters, without \\ / ? * [ ] : '`);
  }
  if (taken.some((t) => t.toLowerCase() === name.toLowerCase())) throw new Error(`there already is a sheet "${name}"`);
}

export function newOdsWorkbook(names = ['Sheet1'], template = false) {
  names.forEach((n, i) => checkOdsSheetName(n, names.slice(0, i)));
  const tables = names.map((n) => `<table:table table:name="${xmlEsc(n)}"><table:table-column/><table:table-row><table:table-cell/></table:table-row></table:table>`).join('');
  const styles = `${HEAD}<office:document-styles ${CONTENT_NS} office:version="1.2"><office:styles/><office:automatic-styles/><office:master-styles/></office:document-styles>`;
  const content = `${HEAD}<office:document-content ${CONTENT_NS} office:version="1.2"><office:automatic-styles/><office:body><office:spreadsheet>${tables}</office:spreadsheet></office:body></office:document-content>`;
  return makeOdfPackage(template ? ODF_MIME.ots : ODF_MIME.ods, content, styles);
}

/** Converts an Excel-style formula (=SUM(A1:B5)) into OpenFormula (of:=SUM([.A1:.B5])). */
export function toOpenFormula(formula) {
  const f = formula.startsWith('=') ? formula : `=${formula}`;
  if (f.startsWith('of:')) return f;
  // Replace bare cell refs/ranges outside double-quoted strings with [.REF] syntax.
  let out = '', inStr = false;
  for (let i = 0; i < f.length; i++) {
    const ch = f[i];
    if (ch === '"') { inStr = !inStr; out += ch; continue; }
    if (inStr) { out += ch; continue; }
    const rest = f.slice(i);
    // Already bracketed OpenFormula reference — copy verbatim.
    if (ch === '[') {
      const end = rest.indexOf(']');
      if (end > 0) { out += rest.slice(0, end + 1); i += end; continue; }
    }
    const rangeMatch = /^(?:'([^']+)'|([A-Za-z_][A-Za-z0-9_.]*))!(\$?[A-Z]{1,3}\$?[1-9]\d*)(?::(\$?[A-Z]{1,3}\$?[1-9]\d*))?/.exec(rest);
    if (rangeMatch && (i === 0 || !/[A-Za-z0-9_.]/.test(f[i - 1]))) {
      const sh = rangeMatch[1] ?? rangeMatch[2];
      const qsh = /^[A-Za-z_][A-Za-z0-9_]*$/.test(sh) ? sh : `'${sh}'`;
      out += rangeMatch[4] ? `[${qsh}.${rangeMatch[3]}:${qsh}.${rangeMatch[4]}]` : `[${qsh}.${rangeMatch[3]}]`;
      i += rangeMatch[0].length - 1;
      continue;
    }
    const cellMatch = /^(\$?[A-Z]{1,3}\$?[1-9]\d*)(?::(\$?[A-Z]{1,3}\$?[1-9]\d*))?/.exec(rest);
    if (cellMatch && (i === 0 || !/[A-Za-z0-9_.]/.test(f[i - 1])) && rest[cellMatch[0].length] !== '(') {
      out += cellMatch[2] ? `[.${cellMatch[1]}:.${cellMatch[2]}]` : `[.${cellMatch[1]}]`;
      i += cellMatch[0].length - 1;
      continue;
    }
    out += ch;
  }
  return `of:${out}`;
}

/** Splits a repeated row or cell element so the item at `targetIdx` (0-based from `startIdx`) is standalone. */
function ensureRowAt(doc, table, rowIdx) {
  let cursor = 0;
  for (const row of kids(table, 'table-row')) {
    const rep = Number(attr(row, 'table', 'number-rows-repeated')) || 1;
    if (rowIdx >= cursor && rowIdx < cursor + rep) {
      if (rep === 1) return row;
      const before = rowIdx - cursor;
      const after = rep - before - 1;
      const target = row.cloneNode(true);
      delAttr(target, 'table', 'number-rows-repeated');
      if (before > 0) {
        const pre = row.cloneNode(true);
        if (before === 1) delAttr(pre, 'table', 'number-rows-repeated');
        else setAttr(pre, 'table', 'number-rows-repeated', before);
        table.insertBefore(pre, row);
      }
      table.insertBefore(target, row);
      if (after > 0) {
        if (after === 1) delAttr(row, 'table', 'number-rows-repeated');
        else setAttr(row, 'table', 'number-rows-repeated', after);
      } else {
        table.removeChild(row);
      }
      return target;
    }
    cursor += rep;
  }
  while (cursor <= rowIdx) {
    const r = mk(doc, 'table', 'table-row');
    table.appendChild(r);
    if (cursor === rowIdx) return r;
    cursor++;
  }
}

function ensureCellAt(doc, row, colIdx) {
  let cursor = 0;
  for (const cell of kids(row)) {
    if (cell.localName !== 'table-cell' && cell.localName !== 'covered-table-cell') continue;
    const rep = Number(attr(cell, 'table', 'number-columns-repeated')) || 1;
    if (colIdx >= cursor && colIdx < cursor + rep) {
      if (cell.localName === 'covered-table-cell') {
        throw new Error(`column ${colIdx + 1} is inside a merged cell; edit the top-left cell instead`);
      }
      if (rep === 1) return cell;
      const before = colIdx - cursor;
      const after = rep - before - 1;
      const target = cell.cloneNode(true);
      delAttr(target, 'table', 'number-columns-repeated');
      if (before > 0) {
        const pre = cell.cloneNode(true);
        if (before === 1) delAttr(pre, 'table', 'number-columns-repeated');
        else setAttr(pre, 'table', 'number-columns-repeated', before);
        row.insertBefore(pre, cell);
      }
      row.insertBefore(target, cell);
      if (after > 0) {
        if (after === 1) delAttr(cell, 'table', 'number-columns-repeated');
        else setAttr(cell, 'table', 'number-columns-repeated', after);
      } else {
        row.removeChild(cell);
      }
      return target;
    }
    cursor += rep;
  }
  while (cursor <= colIdx) {
    const c = mk(doc, 'table', 'table-cell');
    row.appendChild(c);
    if (cursor === colIdx) return c;
    cursor++;
  }
}

function clearCellValue(cell) {
  for (const name of ['value-type', 'value', 'boolean-value', 'date-value', 'time-value', 'string-value']) {
    delAttr(cell, 'office', name);
  }
  delAttr(cell, 'table', 'formula');
  for (const ch of kids(cell, 'p')) cell.removeChild(ch);
}

function cellDisplay(cell) {
  const f = attr(cell, 'table', 'formula');
  if (f) return f.replace(/^of:/, '');
  const p = kid(cell, 'p');
  if (p) return odfParagraphText(p);
  const t = attr(cell, 'office', 'value-type');
  if (t === 'float' || t === 'currency' || t === 'percentage') return attr(cell, 'office', 'value');
  if (t === 'boolean') return attr(cell, 'office', 'boolean-value').toUpperCase();
  if (t === 'date') return attr(cell, 'office', 'date-value');
  return '';
}

function fillOdsCell(doc, cell, edit) {
  clearCellValue(cell);
  if (edit.formula != null) {
    const raw = String(edit.formula).trim();
    if (!raw) return '';
    setAttr(cell, 'table', 'formula', toOpenFormula(raw));
    setAttr(cell, 'office', 'value-type', 'float');
    cell.appendChild(mk(doc, 'text', 'p', {}, raw.startsWith('=') ? raw : `=${raw}`));
    return raw.startsWith('=') ? raw : `=${raw}`;
  }
  const v = edit.value;
  if (v == null || v === '') return '';
  if (typeof v === 'boolean') {
    setAttr(cell, 'office', 'value-type', 'boolean');
    setAttr(cell, 'office', 'boolean-value', v ? 'true' : 'false');
    cell.appendChild(mk(doc, 'text', 'p', {}, v ? 'TRUE' : 'FALSE'));
    return v ? 'TRUE' : 'FALSE';
  }
  if (typeof v === 'number') {
    if (!Number.isFinite(v)) throw new Error(`${v} is not a finite number`);
    setAttr(cell, 'office', 'value-type', 'float');
    setAttr(cell, 'office', 'value', String(v));
    cell.appendChild(mk(doc, 'text', 'p', {}, String(v)));
    return String(v);
  }
  const s = String(v);
  if (/^\d{4}-\d{2}-\d{2}$/.test(s)) {
    const [y, m, d] = s.split('-').map(Number);
    const dt = new Date(Date.UTC(y, m - 1, d));
    if (dt.getUTCMonth() === m - 1 && dt.getUTCDate() === d) {
      setAttr(cell, 'office', 'value-type', 'date');
      setAttr(cell, 'office', 'date-value', s);
      cell.appendChild(mk(doc, 'text', 'p', {}, s));
      return s;
    }
  }
  setAttr(cell, 'office', 'value-type', 'string');
  cell.appendChild(mk(doc, 'text', 'p', {}, s));
  return s;
}

function ensureBoldStyle(doc, cell, bold) {
  const styles = autoStyles(doc);
  const current = attr(cell, 'table', 'style-name');
  const existing = current ? kids(styles, 'style').find((s) => attr(s, 'style', 'name') === current) : null;
  const styleName = `ce_b${bold ? '1' : '0'}_${current || 'def'}`;
  let target = kids(styles, 'style').find((s) => attr(s, 'style', 'name') === styleName);
  if (!target) {
    target = existing ? existing.cloneNode(true) : mk(doc, 'style', 'style', { 'style:family': 'table-cell' });
    setAttr(target, 'style', 'name', styleName);
    let tp = kid(target, 'text-properties');
    if (!tp) {
      tp = mk(doc, 'style', 'text-properties');
      target.appendChild(tp);
    }
    setAttr(tp, 'fo', 'font-weight', bold ? 'bold' : 'normal');
    styles.appendChild(target);
  }
  setAttr(cell, 'table', 'style-name', styleName);
}

/** Finds the last 0-based row index with non-empty content in an ODS table. */
function lastUsedOdsRow(table) {
  let cursor = 0, last = -1;
  for (const row of kids(table, 'table-row')) {
    const rep = Number(attr(row, 'table', 'number-rows-repeated')) || 1;
    const hasData = kids(row, 'table-cell').some((c) => {
      if (attr(c, 'table', 'formula')) return true;
      if (attr(c, 'office', 'value-type')) return true;
      return Boolean(kid(c, 'p') && odfParagraphText(kid(c, 'p')).length > 0);
    });
    if (hasData) last = cursor + rep - 1;
    cursor += rep;
  }
  return last;
}

export function editOds(bytes, { edits = [], append_rows = [], add_sheets = [] }) {
  const { zip, mime } = openOdf(bytes);
  const doc = zip.xml('content.xml');
  const spreadsheet = els(doc, 'spreadsheet')[0];
  if (!spreadsheet) throw new Error('this is not an .ods spreadsheet');
  const log = [];

  const getTables = () => kids(spreadsheet, 'table');
  const findTable = (name) => {
    const all = getTables();
    const found = name
      ? all.find((t) => attr(t, 'table', 'name') === name) ?? all.find((t) => attr(t, 'table', 'name').toLowerCase() === name.toLowerCase())
      : all[0];
    if (!found) throw new Error(`there is no sheet "${name}"; the sheets are: ${all.map((t) => attr(t, 'table', 'name')).join(', ')}`);
    return found;
  };

  for (const name of add_sheets) {
    checkOdsSheetName(name, getTables().map((t) => attr(t, 'table', 'name')));
    const t = mk(doc, 'table', 'table', { 'table:name': name });
    t.appendChild(mk(doc, 'table', 'table-column'));
    const r = mk(doc, 'table', 'table-row');
    r.appendChild(mk(doc, 'table', 'table-cell'));
    t.appendChild(r);
    spreadsheet.appendChild(t);
    log.push({ sheet: name, note: 'new sheet' });
  }

  for (const e of edits) {
    const table = findTable(e.sheet);
    const sheetName = attr(table, 'table', 'name');
    const at = parseCell(e.cell);
    const row = ensureRowAt(doc, table, at.row);
    const cell = ensureCellAt(doc, row, at.col);
    const setsValue = 'value' in e || e.formula != null;
    if (setsValue) {
      const before = cellDisplay(cell);
      const after = fillOdsCell(doc, cell, e);
      if (before !== after) log.push({ sheet: sheetName, cell: at.ref, before, after });
    }
    if (e.bold != null) {
      ensureBoldStyle(doc, cell, Boolean(e.bold));
      if (!setsValue) log.push({ sheet: sheetName, cell: at.ref, note: 'format changed' });
    }
    if (e.format != null && !setsValue) {
      log.push({ sheet: sheetName, cell: at.ref, note: 'format noted' });
    }
  }

  for (const a of append_rows) {
    const table = findTable(a.sheet);
    const sheetName = attr(table, 'table', 'name');
    const last = lastUsedOdsRow(table);
    (a.rows ?? []).forEach((values, i) => {
      if (!Array.isArray(values)) throw new Error('each new row must be a list of values');
      const rowIdx = last + 1 + i;
      const row = ensureRowAt(doc, table, rowIdx);
      values.forEach((value, col) => {
        const ref = cellName(rowIdx, col);
        const formula = typeof value === 'string' && value.startsWith('=') ? value : undefined;
        const cell = ensureCellAt(doc, row, col);
        const before = cellDisplay(cell);
        const after = fillOdsCell(doc, cell, formula ? { formula } : { value });
        if (before !== after) log.push({ sheet: sheetName, cell: ref, before, after });
      });
    });
  }

  zip.touch('content.xml');
  return {
    bytes: saveOdf(zip, mime || ODF_MIME.ods),
    log,
    hasFormulas: els(doc, 'table-cell').some((c) => Boolean(attr(c, 'table', 'formula'))),
  };
}

// =============================================================================
// ODP / OTP — OpenDocument Presentation
// =============================================================================

export function readOdp(bytes) {
  const { zip } = openOdf(bytes);
  const pres = els(zip.xml('content.xml'), 'presentation')[0];
  if (!pres) throw new Error('this is not an .odp presentation');
  const pages = kids(pres, 'page');
  return pages.map((page, i) => {
    const lines = [];
    for (const child of kids(page)) {
      if (child.localName === 'notes') continue;
      if (child.localName === 'frame') {
        const pClass = attr(child, 'presentation', 'class');
        const tbl = kid(child, 'table');
        const img = kid(child, 'image');
        const box = kid(child, 'text-box');
        if (tbl) {
          for (const row of els(tbl, 'table-row')) {
            const cells = kids(row, 'table-cell').map((c) => kids(c, 'p').map(odfParagraphText).join(' ').replaceAll('|', '\\|'));
            lines.push(`| ${cells.join(' | ')} |`);
          }
        } else if (box) {
          for (const el of kids(box)) {
            if (el.localName === 'p' || el.localName === 'h') {
              const t = odfParagraphText(el);
              if (t.trim()) lines.push(pClass === 'title' ? `# ${t}` : t);
            } else if (el.localName === 'list') {
              for (const item of els(el, 'list-item')) {
                const t = kids(item, 'p').map(odfParagraphText).join(' ').trim();
                if (t) lines.push(`- ${t}`);
              }
            }
          }
        } else if (img) {
          const title = text(kid(child, 'title')) || text(kid(child, 'desc')) || attr(child, 'draw', 'name');
          lines.push(`[Picture${title ? `: ${title}` : ''}]`);
        }
      }
    }
    const notesEl = kid(page, 'notes');
    const noteText = notesEl ? els(notesEl, 'p').map(odfParagraphText).filter(Boolean).join('\n').trim() : '';
    return `## Slide ${i + 1}\n${lines.join('\n')}${noteText ? `\n[Notes] ${noteText}` : ''}`;
  }).join('\n\n');
}

function slideBodyXml(s, index, theme, imageEntry) {
  const layout = s.layout ?? (!s.text && !s.right && !s.table && !s.image && s.subtitle ? 'section' : (index === 0 && !s.text && !s.table ? 'title' : 'content'));
  const frames = [];
  if (s.title) {
    const y = layout === 'title' || layout === 'section' ? '6cm' : '1.1cm';
    const h = layout === 'title' || layout === 'section' ? '2.8cm' : '1.8cm';
    const st = layout === 'title' || layout === 'section' ? 'T_Hero' : 'T_Title';
    frames.push(`<draw:frame draw:name="Title ${index + 1}" presentation:class="title" svg:x="1.6cm" svg:y="${y}" svg:width="24.8cm" svg:height="${h}"><draw:text-box><text:p text:style-name="${st}">${xmlEsc(s.title)}</text:p></draw:text-box></draw:frame>`);
  }
  if (s.subtitle) {
    const y = layout === 'title' || layout === 'section' ? '9.2cm' : '3cm';
    frames.push(`<draw:frame draw:name="Subtitle ${index + 1}" presentation:class="subtitle" svg:x="1.6cm" svg:y="${y}" svg:width="24.8cm" svg:height="2cm"><draw:text-box><text:p text:style-name="T_Sub">${xmlEsc(s.subtitle)}</text:p></draw:text-box></draw:frame>`);
  }
  const hasTwo = Boolean(s.text && (s.right || s.table || s.image));
  if (s.text) {
    const w = hasTwo ? '11.9cm' : '24.8cm';
    const paras = renderSlideMarkdown(s.text);
    frames.push(`<draw:frame draw:name="Body ${index + 1}" presentation:class="outline" svg:x="1.6cm" svg:y="3.6cm" svg:width="${w}" svg:height="10.2cm"><draw:text-box>${paras}</draw:text-box></draw:frame>`);
  }
  if (s.right) {
    const paras = renderSlideMarkdown(s.right);
    frames.push(`<draw:frame draw:name="Right ${index + 1}" svg:x="14.5cm" svg:y="3.6cm" svg:width="11.9cm" svg:height="10.2cm"><draw:text-box>${paras}</draw:text-box></draw:frame>`);
  }
  if (s.table?.length) {
    const x = s.text ? '14.5cm' : '1.6cm';
    const w = s.text ? '11.9cm' : '24.8cm';
    const cols = `<table:table-column table:number-columns-repeated="${s.table[0].length}"/>`;
    const rows = s.table.map((r, ri) => `<table:table-row>${r.map((c) => `<table:table-cell table:style-name="${ri === 0 ? 'TC_Head' : 'TC_Body'}" office:value-type="string"><text:p text:style-name="${ri === 0 ? 'T_BodyBold' : 'T_Body'}">${xmlEsc(c ?? '')}</text:p></table:table-cell>`).join('')}</table:table-row>`).join('');
    frames.push(`<draw:frame draw:name="Table ${index + 1}" svg:x="${x}" svg:y="3.6cm" svg:width="${w}" svg:height="9cm"><table:table>${cols}${rows}</table:table></draw:frame>`);
  }
  if (imageEntry) {
    const x = s.text ? '14.5cm' : s.title ? '4cm' : '0cm';
    const y = s.title ? '3.6cm' : '0cm';
    const w = s.text ? '11.9cm' : s.title ? '20cm' : '28cm';
    const h = s.title ? '10.2cm' : '15.75cm';
    const alt = s.image_alt ? `<svg:title>${xmlEsc(s.image_alt)}</svg:title>` : '';
    frames.push(`<draw:frame draw:name="${xmlEsc(s.image_alt || `Picture ${index + 1}`)}" svg:x="${x}" svg:y="${y}" svg:width="${w}" svg:height="${h}"><draw:image xlink:href="${imageEntry}" xlink:type="simple" xlink:show="embed" xlink:actuate="onLoad"/>${alt}</draw:frame>`);
  }
  const notes = s.notes ? `<presentation:notes><draw:frame presentation:class="notes" svg:x="1cm" svg:y="10cm" svg:width="19cm" svg:height="12cm"><draw:text-box>${s.notes.split('\n').map((l) => `<text:p>${xmlEsc(l)}</text:p>`).join('')}</draw:text-box></draw:frame></presentation:notes>` : '';
  return `<draw:page draw:name="page${index + 1}" draw:style-name="${layout === 'title' || layout === 'section' ? 'dp_accent' : 'dp_plain'}" draw:master-page-name="Default">${frames.join('')}${notes}</draw:page>`;
}

function renderSlideMarkdown(md) {
  const tokens = marked.lexer(String(md));
  return tokens.map((t) => {
    if (t.type === 'list') {
      return `<text:list>${t.items.map((item) => `<text:list-item><text:p text:style-name="T_Body">${inlineOdf(item.tokens[0]?.tokens ?? [item])}</text:p></text:list-item>`).join('')}</text:list>`;
    }
    if (t.type === 'paragraph' || t.type === 'heading' || t.type === 'text') {
      return `<text:p text:style-name="T_Body">${inlineOdf(t.tokens ?? [t])}</text:p>`;
    }
    return '';
  }).join('') || '<text:p text:style-name="T_Body"/>';
}

function parseSlideList(spec, max) {
  const out = new Set();
  for (const part of String(spec).split(',')) {
    const m = /^\s*(\d+)(?:\s*-\s*(\d+))?\s*$/.exec(part);
    if (!m) throw new Error(`"${part}" is not a slide number or range`);
    const a = Number(m[1]), b = m[2] ? Number(m[2]) : a;
    if (a < 1 || b > max || a > b) throw new Error(`slide range ${part.trim()} is outside 1–${max}`);
    for (let i = a; i <= b; i++) out.add(i);
  }
  return out;
}

export function editOdp(oldBytes, args = {}, files = new Map(), template = false) {
  const accent = /^#[0-9a-f]{6}$/i.test(args.accent ?? '') ? args.accent : '#2A5C8F';
  const dark = args.style === 'dark';
  const bg = dark ? '#181A20' : '#FFFFFF';
  const fg = dark ? '#F2F4F8' : '#1E232B';
  const sub = dark ? '#B8C0CC' : '#556070';
  const font = args.font || 'Liberation Sans';
  const log = [];

  if (!oldBytes) {
    if (!args.slides?.length) throw new Error('give slides to create a new .odp presentation');
    const extraFiles = {};
    const pagesXml = args.slides.map((s, i) => {
      let imageEntry;
      if (s.image && files.has(s.image)) {
        const ext = s.image.split('.').pop().toLowerCase().replace(/[^a-z0-9]/g, '') || 'png';
        imageEntry = `Pictures/img${i + 1}.${ext}`;
        extraFiles[imageEntry] = files.get(s.image);
      }
      log.push({ after: `Slide ${i + 1}${s.title ? `: ${s.title}` : ''}` });
      return slideBodyXml(s, i, { accent, bg, fg, sub, font }, imageEntry);
    }).join('');
    const auto =
      `<style:style style:name="dp_plain" style:family="drawing-page"><style:drawing-page-properties draw:fill="solid" draw:fill-color="${bg}"/></style:style>` +
      `<style:style style:name="dp_accent" style:family="drawing-page"><style:drawing-page-properties draw:fill="solid" draw:fill-color="${dark ? '#111827' : accent}"/></style:style>` +
      `<style:style style:name="T_Hero" style:family="paragraph"><style:text-properties fo:color="#FFFFFF" fo:font-size="40pt" fo:font-weight="bold" style:font-name="${xmlEsc(font)}"/></style:style>` +
      `<style:style style:name="T_Title" style:family="paragraph"><style:text-properties fo:color="${fg}" fo:font-size="26pt" fo:font-weight="bold" style:font-name="${xmlEsc(font)}"/></style:style>` +
      `<style:style style:name="T_Sub" style:family="paragraph"><style:text-properties fo:color="#E5E9F0" fo:font-size="18pt" style:font-name="${xmlEsc(font)}"/></style:style>` +
      `<style:style style:name="T_Body" style:family="paragraph"><style:text-properties fo:color="${fg}" fo:font-size="16pt" style:font-name="${xmlEsc(font)}"/></style:style>` +
      `<style:style style:name="T_BodyBold" style:family="paragraph"><style:text-properties fo:color="#FFFFFF" fo:font-size="14pt" fo:font-weight="bold" style:font-name="${xmlEsc(font)}"/></style:style>` +
      `<style:style style:name="T_Bold" style:family="text"><style:text-properties fo:font-weight="bold"/></style:style>` +
      `<style:style style:name="T_Italic" style:family="text"><style:text-properties fo:font-style="italic"/></style:style>` +
      `<style:style style:name="TC_Head" style:family="table-cell"><style:table-cell-properties fo:background-color="${accent}" fo:padding="0.2cm" fo:border="0.5pt solid ${accent}"/></style:style>` +
      `<style:style style:name="TC_Body" style:family="table-cell"><style:table-cell-properties fo:background-color="${dark ? '#232732' : '#F6F8FA'}" fo:padding="0.2cm" fo:border="0.5pt solid #CBD5E1"/></style:style>`;
    const styles = `${HEAD}<office:document-styles ${CONTENT_NS} office:version="1.2"><office:styles/><office:automatic-styles>` +
      `<style:page-layout style:name="PM1"><style:page-layout-properties fo:page-width="28cm" fo:page-height="15.75cm" print-orientation="landscape" fo:margin-top="0cm" fo:margin-bottom="0cm" fo:margin-left="0cm" fo:margin-right="0cm"/></style:page-layout>` +
      `</office:automatic-styles><office:master-styles><style:master-page style:name="Default" style:page-layout-name="PM1"/></office:master-styles></office:document-styles>`;
    const content = `${HEAD}<office:document-content ${CONTENT_NS} office:version="1.2"><office:automatic-styles>${auto}</office:automatic-styles><office:body><office:presentation>${pagesXml}</office:presentation></office:body></office:document-content>`;
    const bytes = makeOdfPackage(template ? ODF_MIME.otp : ODF_MIME.odp, content, styles, extraFiles);
    return { bytes, log, notes: [], count: args.slides.length };
  }

  const { zip, mime } = openOdf(oldBytes);
  const doc = zip.xml('content.xml');
  const pres = els(doc, 'presentation')[0];
  if (!pres) throw new Error('this is not an .odp presentation');

  // 1. In-place text replacements
  for (const r of args.replace ?? []) {
    const pages = kids(pres, 'page');
    if (r.slide != null) {
      const target = pages[r.slide - 1];
      if (!target) throw new Error(`there is no slide ${r.slide}`);
      const count = replaceInNode(target, r.find, r.replace);
      if (!count) throw new Error(`"${r.find}" is not on slide ${r.slide}`);
      zip.touch('content.xml');
      log.push({ before: r.find, after: r.replace });
    } else {
      const count = replaceInOdfParts(zip, ['content.xml'], r.find, r.replace, 'presentation');
      log.push({ before: r.find, after: `${r.replace}${count > 1 ? ` (${count} times)` : ''}` });
    }
  }

  // 2. Replace or update existing slides / add new slides
  if (args.slides?.length) {
    let imgSeq = Object.keys(zip.parts).filter((p) => p.startsWith('Pictures/')).length;
    const toAdd = [];
    for (const s of args.slides) {
      let imageEntry;
      if (s.image && files.has(s.image)) {
        const ext = s.image.split('.').pop().toLowerCase().replace(/[^a-z0-9]/g, '') || 'png';
        imageEntry = `Pictures/img${++imgSeq}.${ext}`;
        const media = { png: 'image/png', jpg: 'image/jpeg', jpeg: 'image/jpeg', gif: 'image/gif' }[ext] ?? 'application/octet-stream';
        zip.parts[imageEntry] = files.get(s.image);
        addManifestEntry(zip, imageEntry, media);
      }
      if (s.number != null) {
        const pages = kids(pres, 'page');
        const target = pages[s.number - 1];
        if (!target) throw new Error(`there is no slide ${s.number}`);
        const keys = Object.keys(s).filter((k) => k !== 'number');
        if (keys.length === 1 && keys[0] === 'notes') {
          let notesEl = kid(target, 'notes');
          if (notesEl) target.removeChild(notesEl);
          if (s.notes) {
            notesEl = parse(`${HEAD}<presentation:notes ${CONTENT_NS}><draw:frame presentation:class="notes" svg:x="1cm" svg:y="10cm" svg:width="19cm" svg:height="12cm"><draw:text-box>${s.notes.split('\n').map((l) => `<text:p>${xmlEsc(l)}</text:p>`).join('')}</draw:text-box></draw:frame></presentation:notes>`).documentElement;
            target.appendChild(doc.importNode(notesEl, true));
          }
          log.push({ after: `Updated notes on slide ${s.number}` });
        } else {
          const parsed = parse(`${HEAD}<root ${CONTENT_NS}>${slideBodyXml(s, s.number - 1, { accent, bg, fg, sub, font }, imageEntry)}</root>`).documentElement;
          pres.replaceChild(doc.importNode(parsed.firstChild, true), target);
          log.push({ after: `Updated slide ${s.number}${s.title ? `: ${s.title}` : ''}` });
        }
        zip.touch('content.xml');
      } else {
        toAdd.push({ s, imageEntry });
      }
    }
    if (toAdd.length) {
      const pages = kids(pres, 'page');
      const insertAt = args.at != null ? Math.min(Math.max(1, args.at), pages.length + 1) - 1 : pages.length;
      const before = pages[insertAt] ?? null;
      toAdd.forEach(({ s, imageEntry }, idx) => {
        const parsed = parse(`${HEAD}<root ${CONTENT_NS}>${slideBodyXml(s, insertAt + idx, { accent, bg, fg, sub, font }, imageEntry)}</root>`).documentElement;
        pres.insertBefore(doc.importNode(parsed.firstChild, true), before);
        log.push({ after: `Added slide ${insertAt + idx + 1}${s.title ? `: ${s.title}` : ''}` });
      });
      zip.touch('content.xml');
    }
  }

  // 3. Delete slides
  if (args.delete) {
    const pages = kids(pres, 'page');
    const del = parseSlideList(args.delete, pages.length);
    for (let i = pages.length; i >= 1; i--) {
      if (del.has(i)) {
        pres.removeChild(pages[i - 1]);
        log.push({ before: `Deleted slide ${i}` });
      }
    }
    zip.touch('content.xml');
  }

  // 4. Reorder slides
  if (args.order) {
    const pages = kids(pres, 'page');
    const n = pages.length;
    if (args.order.length !== n || new Set(args.order).size !== n || args.order.some((x) => x < 1 || x > n)) {
      throw new Error(`order must name every slide from 1 to ${n} once`);
    }
    for (const p of pages) pres.removeChild(p);
    for (const num of args.order) pres.appendChild(pages[num - 1]);
    log.push({ after: `Reordered slides: ${args.order.join(', ')}` });
    zip.touch('content.xml');
  }

  const count = kids(pres, 'page').length;
  return { bytes: saveOdf(zip, mime || ODF_MIME.odp), log, notes: [], count };
}

function replaceInNode(node, find, replace) {
  let count = 0;
  for (const p of [...els(node, 'p'), ...els(node, 'h')]) {
    const nodes = ownTextNodes(p);
    const whole = nodes.map((n) => n.nodeValue ?? '').join('');
    const hits = [];
    for (let i = whole.indexOf(find); i >= 0; i = whole.indexOf(find, i + find.length)) hits.push(i);
    for (const start of hits.reverse()) {
      let at = 0, put = false;
      for (const n of nodes) {
        const s = n.nodeValue ?? '';
        const from = Math.max(0, start - at), to = Math.min(s.length, start + find.length - at);
        at += s.length;
        if (from >= s.length || to <= 0) continue;
        n.nodeValue = s.slice(0, from) + (put ? '' : replace) + s.slice(to);
        put = true;
      }
      count++;
    }
  }
  return count;
}

// =============================================================================
// ODG / ODF — Graphics & Formula read helpers
// =============================================================================

export function readOdg(bytes) {
  const { zip } = openOdf(bytes);
  const drawing = els(zip.xml('content.xml'), 'drawing')[0];
  if (!drawing) throw new Error('this is not an .odg drawing');
  return kids(drawing, 'page').map((page, i) => {
    const lines = els(page, 'p').map(odfParagraphText).filter((t) => t.trim());
    return `## Page ${i + 1}\n${lines.join('\n')}`;
  }).join('\n\n');
}

export function readOdfFormula(bytes) {
  const { zip } = openOdf(bytes);
  const doc = zip.xml('content.xml');
  const ann = els(doc, 'annotation')[0];
  if (ann) return text(ann).trim();
  const math = els(doc, 'math')[0];
  if (math) return text(math).replace(/\s+/g, ' ').trim();
  return text(doc.documentElement).replace(/\s+/g, ' ').trim();
}
