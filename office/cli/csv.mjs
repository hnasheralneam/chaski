// Edits delimited text while keeping its separator, line ends, and byte order mark.
import { colName, parseCell } from './cells.mjs';

export function parseCsv(input) {
  const bom = input.startsWith('\uFEFF');
  const s = bom ? input.slice(1) : input;
  const newline = s.includes('\r\n') ? '\r\n' : '\n';
  const first = s.slice(0, s.search(/\r?\n|$/));
  const sep = ['\t', ';', ','].reduce((best, c) => (first.split(c).length > first.split(best).length ? c : best), ',');
  const rows = [];
  let row = [], field = '', quoted = false, any = false;
  const end = () => { row.push(field); field = ''; };
  for (let i = 0; i < s.length; i++) {
    const c = s[i];
    any = true;
    if (quoted) {
      if (c === '"' && s[i + 1] === '"') { field += '"'; i++; } else if (c === '"') quoted = false; else field += c;
    } else if (c === '"' && field === '') quoted = true;
    else if (c === sep) end();
    else if (c === '\n' || c === '\r') {
      if (c === '\r' && s[i + 1] === '\n') i++;
      end(); rows.push(row); row = []; any = false;
    } else field += c;
  }
  if (any) { end(); rows.push(row); }
  return { rows, sep, newline, bom };
}

export function formatCsv({ rows, sep, newline, bom }) {
  const quote = (v) => (v.includes(sep) || /["\r\n]/.test(v) || /^\s|\s$/.test(v) ? `"${v.replaceAll('"', '""')}"` : v);
  return (bom ? '\uFEFF' : '') + rows.map((r) => r.map(quote).join(sep) + newline).join('');
}

export function editCsv(input, { edits = [], append_rows = [], add_sheets = [] }, tab = false) {
  if (add_sheets.length) throw new Error('a CSV file has only one sheet; use an .xlsx file for several');
  const csv = input ? parseCsv(input) : { rows: [], sep: tab ? '\t' : ',', newline: '\n', bom: false };
  const log = [];
  const put = (row, col, value) => {
    while (csv.rows.length <= row) csv.rows.push([]);
    const cells = csv.rows[row];
    while (cells.length <= col) cells.push('');
    const next = value == null ? '' : String(value);
    if (cells[col] !== next) log.push({ sheet: '', cell: colName(col) + (row + 1), before: cells[col], after: next });
    cells[col] = next;
  };
  for (const e of edits) {
    if (e.formula != null) throw new Error('a CSV file cannot hold formulas; use an .xlsx file');
    const { row, col } = parseCell(e.cell);
    put(row, col, e.value);
  }
  for (const { rows } of append_rows) for (const r of rows) { const at = csv.rows.length; r.forEach((v, col) => put(at, col, v)); }
  return { text: formatCsv(csv), log };
}
