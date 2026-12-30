// What the grid needs to know about a workbook.
import * as XLSX from 'xlsx';
import { cellName, inRange } from '../cli/cells.mjs';

export function parseBook(bytes, type) {
  const plain = type === 'csv' || type === 'tsv';
  try {
    const book = XLSX.read(plain ? new TextDecoder().decode(bytes) : bytes, { type: plain ? 'string' : 'array', raw: plain, cellFormula: true, cellNF: true, cellStyles: true, sheetStubs: true, cellHTML: false, cellText: true });
    return { names: book.SheetNames.filter((n) => book.Sheets[n]?.['!type'] !== 'chart' && !book.Workbook?.Sheets?.find((s) => s.name === n)?.Hidden), sheets: book.Sheets, plain };
  } catch (e) {
    throw new Error(/password|encrypt/i.test(e.message) ? 'This workbook is protected with a password.' : 'This workbook is damaged and cannot be shown.');
  }
}

export function sheetView(book, name, editable) {
  const ws = book.sheets[name];
  const ref = ws['!ref'] ? XLSX.utils.decode_range(ws['!ref']) : { e: { r: -1, c: -1 } };
  const merges = (ws['!merges'] ?? []).map((m) => ({ r1: m.s.r, c1: m.s.c, r2: m.e.r, c2: m.e.c }));
  const mergeAt = (row, col) => merges.find((m) => inRange({ row, col }, m));
  const raw = (row, col) => ws[cellName(row, col)];
  return {
    name, merges, editable,
    rows: ref.e.r + 1,
    cols: ref.e.c + 1,
    widths: (ws['!cols'] ?? []).map((c) => (c?.hidden ? 0 : Math.min(400, Math.max(24, c?.wpx ?? 88)))),
    cell(row, col) {
      const c = raw(row, col);
      if (!c || (c.t === 'z' && !c.f)) return null;
      if (c.f && (c.v == null || c.t === 'z')) return { text: `=${c.f}`, kind: 'pending' };
      return { text: c.w ?? String(c.v ?? ''), kind: c.t === 'n' || c.t === 'd' ? 'num' : c.t === 'b' || c.t === 'e' ? 'bool' : '' };
    },
    covered(row, col) { return merges.length > 0 && Boolean(mergeAt(row, col)); },
    origin(p) { const m = mergeAt(p.row, p.col); return m ? { row: m.r1, col: m.c1 } : { row: p.row, col: p.col }; },
    /** What stands in the cell, as one would type it. */
    input(row, col) {
      const c = raw(row, col);
      if (!c) return '';
      if (c.f) return `=${c.f}`;
      if (c.t === 'n' && c.z && XLSX.SSF.is_date(c.z)) return XLSX.SSF.format('yyyy-mm-dd', c.v);
      return c.t === 'b' ? (c.v ? 'TRUE' : 'FALSE') : String(c.v ?? '');
    },
    parse(text) {
      if (book.plain) return { value: text };
      if (/^=./.test(text)) return { formula: text };
      const s = text.trim();
      if (!s) return { value: null };
      if (/^(true|false)$/i.test(s)) return { value: s.toLowerCase() === 'true' };
      // A leading zero means a code, such as a postcode, rather than a number.
      if (/^[-+]?(0|[1-9]\d{0,14})(\.\d+)?$/.test(s) || /^[-+]?\d+(\.\d+)?e[-+]?\d+$/i.test(s)) return { value: Number(s) };
      return { value: text };
    },
  };
}

/** The cells that differ between two versions of a workbook, by sheet, with their earlier text. */
export function compareBooks(before, after) {
  const out = new Map();
  for (const name of after.names) {
    const a = before.sheets[name] ?? {}, b = after.sheets[name], cells = new Map();
    const show = (c) => (!c || (c.t === 'z' && !c.f) ? '' : c.f && c.v == null ? `=${c.f}` : c.w ?? String(c.v ?? ''));
    for (const k of new Set([...Object.keys(a), ...Object.keys(b)])) {
      if (k[0] === '!') continue;
      if (show(a[k]) !== show(b[k]) || (a[k]?.f ?? '') !== (b[k]?.f ?? '')) cells.set(k, show(a[k]));
    }
    if (cells.size) out.set(name, cells);
  }
  return out;
}
