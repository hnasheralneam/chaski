// Changes single cells of an .xlsx or .xlsm file in place. Libraries that load a workbook and save it again lose
// charts, pivot tables, macros, or styles; here every part that is not changed stays byte for byte the same.
import { strToU8, zipSync } from 'fflate';
import * as XLSX from 'xlsx';
import { cellName, dateSerial, inRange, parseCell, parseRange } from './cells.mjs';
import { Package, els, kid, kids, make, relsPath, text } from './zip.mjs';

const NS = 'http://schemas.openxmlformats.org/spreadsheetml/2006/main';
const REL = 'http://schemas.openxmlformats.org/officeDocument/2006/relationships';
const PKG_REL = 'http://schemas.openxmlformats.org/package/2006/relationships';
const WORKSHEET = 'application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml';
const HEAD = '<?xml version="1.0" encoding="UTF-8" standalone="yes"?>\n';
const EMPTY_SHEET = `${HEAD}<worksheet xmlns="${NS}"><sheetData/></worksheet>`;

/** An empty workbook with these sheets. */
export function newWorkbook(names) {
  names.forEach((n, i) => checkSheetName(n, names.slice(0, i)));
  const files = {
    '[Content_Types].xml': `${HEAD}<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/><Override PartName="/xl/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.styles+xml"/>${names.map((_, i) => `<Override PartName="/xl/worksheets/sheet${i + 1}.xml" ContentType="${WORKSHEET}"/>`).join('')}</Types>`,
    '_rels/.rels': `${HEAD}<Relationships xmlns="${PKG_REL}"><Relationship Id="rId1" Type="${REL}/officeDocument" Target="xl/workbook.xml"/></Relationships>`,
    'xl/workbook.xml': `${HEAD}<workbook xmlns="${NS}" xmlns:r="${REL}"><sheets>${names.map((n, i) => `<sheet name="${xmlAttr(n)}" sheetId="${i + 1}" r:id="rId${i + 1}"/>`).join('')}</sheets></workbook>`,
    'xl/_rels/workbook.xml.rels': `${HEAD}<Relationships xmlns="${PKG_REL}">${names.map((_, i) => `<Relationship Id="rId${i + 1}" Type="${REL}/worksheet" Target="worksheets/sheet${i + 1}.xml"/>`).join('')}<Relationship Id="rId${names.length + 1}" Type="${REL}/styles" Target="styles.xml"/></Relationships>`,
    'xl/styles.xml': `${HEAD}<styleSheet xmlns="${NS}"><fonts count="1"><font><sz val="11"/><name val="Calibri"/></font></fonts><fills count="2"><fill><patternFill patternType="none"/></fill><fill><patternFill patternType="gray125"/></fill></fills><borders count="1"><border><left/><right/><top/><bottom/><diagonal/></border></borders><cellStyleXfs count="1"><xf numFmtId="0" fontId="0" fillId="0" borderId="0"/></cellStyleXfs><cellXfs count="1"><xf numFmtId="0" fontId="0" fillId="0" borderId="0" xfId="0"/></cellXfs></styleSheet>`,
  };
  names.forEach((_, i) => { files[`xl/worksheets/sheet${i + 1}.xml`] = EMPTY_SHEET; });
  return zipText(files);
}

const zipText = (files) => zipSync(Object.fromEntries(Object.entries(files).map(([k, v]) => [k, strToU8(v)])));
const xmlAttr = (s) => s.replace(/[&<>"]/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' })[c]);

function checkSheetName(name, taken) {
  if (typeof name !== 'string' || !name.trim() || name.length > 31 || /[\\/?*[\]:]|^'|'$/.test(name)) throw new Error(`"${name}" cannot be a sheet name: use up to 31 characters, without \\ / ? * [ ] :`);
  if (taken.some((t) => t.toLowerCase() === name.toLowerCase())) throw new Error(`there already is a sheet "${name}"`);
}

export class Workbook {
  constructor(bytes) {
    this.zip = new Package(bytes);
    const root = [...this.zip.rels('').values()].find((r) => r.type === 'officeDocument');
    if (!root || !/<(\w+:)?workbook[\s>]/.test(new TextDecoder().decode(this.zip.parts[root.path]?.subarray(0, 4000)))) throw new Error('this is not an .xlsx workbook');
    this.main = root.path;
    this.log = [];
    this.source = bytes;
    this.epoch1904 = ['1', 'true'].includes(els(this.zip.xml(this.main), 'workbookPr')[0]?.getAttribute('date1904') ?? '');
  }

  sheets() {
    const rels = this.zip.rels(this.main);
    return els(this.zip.xml(this.main), 'sheet').map((s) => ({ name: s.getAttribute('name'), ...rels.get(s.getAttributeNS(REL, 'id') || s.getAttribute('r:id')) })).filter((s) => s.type === 'worksheet');
  }

  sheet(name) {
    const all = this.sheets();
    const found = name ? all.find((s) => s.name === name) ?? all.find((s) => s.name.toLowerCase() === name.toLowerCase()) : all[0];
    if (!found) throw new Error(`there is no sheet "${name}"; the sheets are: ${all.map((s) => s.name).join(', ')}`);
    return found;
  }

  /** The workbook as it was opened, with every formula spelled out. */
  values() { return (this.parsed ??= XLSX.read(this.source, { type: 'array', cellFormula: true, cellNF: true, sheetStubs: true })); }

  addSheet(name) {
    checkSheetName(name, this.sheets().map((s) => s.name));
    const { zip, main } = this;
    const book = zip.xml(main), rels = zip.xml(relsPath(main)), types = zip.xml('[Content_Types].xml');
    let n = 1;
    while (zip.has(`xl/worksheets/sheet${n}.xml`)) n++;
    const path = `xl/worksheets/sheet${n}.xml`;
    zip.set(path, EMPTY_SHEET);
    const ids = els(rels, 'Relationship').map((r) => r.getAttribute('Id'));
    let id = ids.length + 1;
    while (ids.includes(`rId${id}`)) id++;
    rels.documentElement.appendChild(make(rels.documentElement, 'Relationship', { Id: `rId${id}`, Type: `${REL}/worksheet`, Target: `/${path}` }));
    types.documentElement.appendChild(make(types.documentElement, 'Override', { PartName: `/${path}`, ContentType: WORKSHEET }));
    const list = els(book, 'sheets')[0];
    const el = make(list, 'sheet', { name, sheetId: Math.max(0, ...els(book, 'sheet').map((s) => Number(s.getAttribute('sheetId')))) + 1 });
    el.setAttributeNS(REL, 'r:id', `rId${id}`);
    list.appendChild(el);
    for (const p of [main, relsPath(main), '[Content_Types].xml']) zip.touch(p);
    this.log.push({ sheet: name, note: 'new sheet' });
  }

  /** Changes one cell. Only what is given changes: a value keeps its format, and a format keeps the value. */
  setCell(sheet, ref, edit) {
    const { path, name } = this.sheet(sheet);
    const at = parseCell(ref);
    const doc = this.zip.xml(path);
    const data = els(doc, 'sheetData')[0];
    this.guardCell(doc, at, name);
    const cell = findCell(data, at);
    const setsValue = 'value' in edit || edit.formula != null;
    if (setsValue) {
      const before = this.show(cell, name, at.ref);
      this.unshare(doc, cell, name);
      for (const c of kids(cell)) cell.removeChild(c);
      cell.removeAttribute('t');
      const after = this.fill(cell, edit);
      if (before !== after) this.log.push({ sheet: name, cell: at.ref, before, after });
    }
    if (edit.format != null || edit.bold != null) {
      this.restyle(cell, edit);
      if (!setsValue) this.log.push({ sheet: name, cell: at.ref, note: 'format changed' });
    }
    this.zip.touch(path);
  }

  /** Array formulas and merged cells keep their value in one cell; writing to another would be lost or do damage. */
  guardCell(doc, at, sheet) {
    for (const m of els(doc, 'mergeCell')) {
      const r = parseRange(m.getAttribute('ref'));
      if (inRange(at, r) && (at.row !== r.r1 || at.col !== r.c1)) throw new Error(`${sheet}!${at.ref} is inside the merged cells ${m.getAttribute('ref')}; change ${cellName(r.r1, r.c1)} instead`);
    }
    for (const f of els(doc, 'f')) {
      if (f.getAttribute('t') === 'array' && f.getAttribute('ref')?.includes(':') && inRange(at, parseRange(f.getAttribute('ref')))) throw new Error(`${sheet}!${at.ref} belongs to an array formula over ${f.getAttribute('ref')}, which can only be changed in Excel`);
    }
  }

  /** Cells may share the formula of one of them. Before that one changes, each gets the formula for itself. */
  unshare(doc, cell, sheet) {
    const f = kid(cell, 'f');
    if (f?.getAttribute('t') !== 'shared') return;
    const id = f.getAttribute('si');
    for (const other of els(doc, 'f')) {
      if (other.getAttribute('t') !== 'shared' || other.getAttribute('si') !== id) continue;
      const spelled = this.values().Sheets[sheet]?.[other.parentNode.getAttribute('r')]?.f;
      if (!spelled) throw new Error(`the formula of ${sheet}!${other.parentNode.getAttribute('r')} cannot be read, so nothing was changed`);
      for (const a of ['t', 'si', 'ref']) other.removeAttribute(a);
      other.textContent = spelled;
    }
  }

  fill(cell, { value, formula }) {
    const add = (name, body, attrs) => cell.appendChild(make(cell, name, attrs, body));
    if (formula != null) {
      const f = String(formula).replace(/^=/, '').trim();
      if (!f) throw new Error('the formula is empty');
      add('f', f);
      return `=${f}`;
    }
    if (value == null || value === '') return '';
    if (typeof value === 'boolean') { cell.setAttribute('t', 'b'); add('v', value ? 1 : 0); return String(value).toUpperCase(); }
    if (typeof value === 'number') {
      if (!Number.isFinite(value)) throw new Error('a value is not a finite number');
      add('v', value);
      return String(value);
    }
    if (typeof value !== 'string') throw new Error('a value must be text, a number, true, false, or null');
    if (/^\d{4}-\d{2}-\d{2}$/.test(value)) {
      add('v', dateSerial(value, this.epoch1904));
      if (!this.isDate(cell)) this.restyle(cell, { format: 'yyyy-mm-dd' });
      return value;
    }
    if (value.length > 32767) throw new Error('a cell holds at most 32,767 characters');
    cell.setAttribute('t', 'inlineStr');
    const t = make(cell, 't', {}, value.replace(/[\0-\x08\x0B\x0C\x0E-\x1F]/g, ''));
    t.setAttribute('xml:space', 'preserve');
    add('is').appendChild(t);
    return value;
  }

  show(cell, sheet, ref) {
    const f = kid(cell, 'f');
    if (f) return `=${text(f) || this.values().Sheets[sheet]?.[ref]?.f || ''}`;
    if (cell.getAttribute('t') === 'inlineStr') return text(kid(cell, 'is'));
    const v = kid(cell, 'v');
    if (!v) return '';
    if (cell.getAttribute('t') === 's') return String(this.values().Sheets[sheet]?.[ref]?.v ?? '');
    if (cell.getAttribute('t') === 'b') return text(v) === '1' ? 'TRUE' : 'FALSE';
    return text(v);
  }

  styles() {
    const rel = [...this.zip.rels(this.main).values()].find((r) => r.type === 'styles');
    if (!rel) throw new Error('the workbook has no styles, so formats cannot be set');
    return rel.path;
  }

  xf(cell) { return kids(els(this.zip.xml(this.styles()), 'cellXfs')[0], 'xf')[Number(cell.getAttribute('s') || 0)]; }

  isDate(cell) {
    const id = Number(this.xf(cell)?.getAttribute('numFmtId') ?? 0);
    const code = els(this.zip.xml(this.styles()), 'numFmt').find((n) => Number(n.getAttribute('numFmtId')) === id)?.getAttribute('formatCode');
    return (id >= 14 && id <= 22) || Boolean(code && XLSX.SSF.is_date(code));
  }

  restyle(cell, { format, bold }) {
    const path = this.styles(), doc = this.zip.xml(path), root = doc.documentElement;
    const list = els(doc, 'cellXfs')[0];
    const xf = this.xf(cell).cloneNode(true);
    if (format != null) {
      const builtin = Object.entries(XLSX.SSF.get_table()).find(([id, code]) => Number(id) < 50 && code === format)?.[0];
      let id = builtin;
      if (id === undefined) {
        let formats = kid(root, 'numFmts');
        if (!formats) root.insertBefore(formats = make(root, 'numFmts', { count: 0 }), root.firstChild);
        const known = kids(formats, 'numFmt');
        id = known.find((n) => n.getAttribute('formatCode') === format)?.getAttribute('numFmtId');
        if (id === undefined) {
          id = Math.max(163, ...known.map((n) => Number(n.getAttribute('numFmtId')))) + 1;
          formats.appendChild(make(formats, 'numFmt', { numFmtId: id, formatCode: format }));
          formats.setAttribute('count', String(known.length + 1));
        }
      }
      xf.setAttribute('numFmtId', String(id));
      xf.setAttribute('applyNumberFormat', '1');
    }
    if (bold != null) {
      const fonts = kid(root, 'fonts'), all = kids(fonts, 'font');
      const font = all[Number(xf.getAttribute('fontId') || 0)].cloneNode(true);
      for (const b of kids(font, 'b')) font.removeChild(b);
      if (bold) font.insertBefore(make(font, 'b'), font.firstChild);
      const same = all.findIndex((f) => f.toString() === font.toString());
      if (same < 0) { fonts.appendChild(font); fonts.setAttribute('count', String(all.length + 1)); }
      xf.setAttribute('fontId', String(same < 0 ? all.length : same));
      xf.setAttribute('applyFont', '1');
    }
    const all = kids(list, 'xf');
    const same = all.findIndex((x) => x.toString() === xf.toString());
    if (same < 0) { list.appendChild(xf); list.setAttribute('count', String(all.length + 1)); }
    cell.setAttribute('s', String(same < 0 ? all.length : same));
    this.zip.touch(path);
  }

  /** Adds rows below the last one that holds something, with the formats of the row above them. */
  appendRows(sheet, rows) {
    const { path, name } = this.sheet(sheet);
    const doc = this.zip.xml(path);
    const used = els(els(doc, 'sheetData')[0], 'c').filter((c) => kids(c).length).map((c) => parseCell(c.getAttribute('r')).row);
    const last = used.reduce((a, b) => Math.max(a, b), -1);
    const styles = new Map(els(els(doc, 'sheetData')[0], 'c').map((c) => [c.getAttribute('r'), c.getAttribute('s')]));
    rows.forEach((values, i) => {
      if (!Array.isArray(values)) throw new Error('each new row must be a list of values');
      values.forEach((value, col) => {
        const formula = typeof value === 'string' && value.startsWith('=') ? value : undefined;
        const ref = cellName(last + 1 + i, col);
        const style = last > 0 ? styles.get(cellName(last, col)) : null;
        if (style && !styles.has(ref)) findCell(els(doc, 'sheetData')[0], parseCell(ref)).setAttribute('s', style);
        this.setCell(name, ref, formula ? { formula } : { value });
      });
    });
    this.growTables(path, last, rows.length);
    this.zip.touch(path);
  }

  growTables(sheetPath, last, count) {
    for (const rel of this.zip.rels(sheetPath).values()) {
      if (rel.type !== 'table') continue;
      const table = this.zip.xml(rel.path).documentElement;
      const r = parseRange(table.getAttribute('ref'));
      if (r.r2 !== last || Number(table.getAttribute('totalsRowCount') || 0)) continue;
      const ref = `${cellName(r.r1, r.c1)}:${cellName(last + count, r.c2)}`;
      table.setAttribute('ref', ref);
      kid(table, 'autoFilter')?.setAttribute('ref', ref);
      this.zip.touch(rel.path);
    }
  }

  formulaCells() {
    return this.sheets().flatMap((s) => els(this.zip.xml(s.path), 'f').map((f) => ({ sheet: s, cell: f.parentNode })));
  }

  /** Drops the results of formulas, which may be out of date after a change, and has Excel work them out on opening. */
  dropResults() {
    const cells = this.formulaCells();
    for (const { sheet, cell } of cells) {
      for (const v of kids(cell, 'v')) cell.removeChild(v);
      cell.removeAttribute('t');
      this.zip.touch(sheet.path);
    }
    const book = this.zip.xml(this.main);
    let calc = els(book, 'calcPr')[0];
    if (!calc) {
      const after = ['definedNames', 'externalReferences', 'functionGroups', 'sheets'].map((n) => kid(book.documentElement, n)).find(Boolean);
      after.parentNode.insertBefore(calc = make(after, 'calcPr'), after.nextSibling);
    }
    calc.setAttribute('fullCalcOnLoad', '1');
    this.zip.touch(this.main);
    const rels = relsPath(this.main);
    for (const r of els(this.zip.xml(rels), 'Relationship').filter((x) => x.getAttribute('Type')?.endsWith('/calcChain'))) {
      const path = this.zip.rels(this.main).get(r.getAttribute('Id')).path;
      r.parentNode.removeChild(r);
      this.zip.touch(rels);
      this.zip.remove(path);
      for (const o of els(this.zip.xml('[Content_Types].xml'), 'Override').filter((x) => x.getAttribute('PartName') === `/${path}`)) o.parentNode.removeChild(o);
      this.zip.touch('[Content_Types].xml');
    }
    return cells.length;
  }

  /** Puts in the results that another program worked out. Those that failed there are left for Excel. */
  fillResults(bytes) {
    const book = XLSX.read(bytes, { type: 'array' });
    let missing = 0;
    for (const { sheet, cell } of this.formulaCells()) {
      const got = book.Sheets[sheet.name]?.[cell.getAttribute('r')];
      if (!got || got.t === 'e' || got.t === 'z' || got.v == null) { missing++; continue; }
      const type = { b: 'b', s: 'str' }[got.t];
      if (type) cell.setAttribute('t', type);
      cell.appendChild(make(cell, 'v', {}, got.t === 'b' ? Number(got.v) : got.v));
      this.zip.touch(sheet.path);
    }
    return missing;
  }

  bytes() { return this.zip.bytes(); }
}

/** The element of a cell, made in its place if the sheet does not have it. */
function findCell(data, { row, ref, col }) {
  const n = row + 1;
  // Rows and cells may leave out their numbers, which then count on from the one before.
  let at = 0;
  const rows = kids(data, 'row').map((el) => ({ el, n: (at = Number(el.getAttribute('r')) || at + 1) }));
  let line = rows.find((r) => r.n === n)?.el;
  if (!line) {
    line = make(data, 'row', { r: n });
    const next = rows.find((r) => r.n > n)?.el;
    next ? data.insertBefore(line, next) : data.appendChild(line);
  }
  at = -1;
  const cells = kids(line, 'c').map((el) => ({ el, col: (at = el.getAttribute('r') ? parseCell(el.getAttribute('r')).col : at + 1) }));
  let cell = cells.find((c) => c.col === col)?.el;
  if (!cell) {
    cell = make(line, 'c', { r: ref });
    const next = cells.find((c) => c.col > col)?.el;
    next ? line.insertBefore(cell, next) : line.appendChild(cell);
    line.removeAttribute('spans');
  }
  return cell;
}

/** Applies what sheet_edit asks for and returns the workbook, unsaved. */
export function editWorkbook(bytes, { edits = [], append_rows = [], add_sheets = [] }) {
  const book = new Workbook(bytes);
  for (const name of add_sheets) book.addSheet(name);
  for (const e of edits) book.setCell(e.sheet, e.cell, e);
  for (const a of append_rows) book.appendRows(a.sheet, a.rows ?? []);
  return book;
}
