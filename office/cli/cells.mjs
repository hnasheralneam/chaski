// Cell addresses.
export function colName(n) {
  let s = '';
  for (n += 1; n > 0; n = Math.floor((n - 1) / 26)) s = String.fromCharCode(65 + ((n - 1) % 26)) + s;
  return s;
}

export function parseCell(ref) {
  const m = /^\$?([A-Z]{1,3})\$?([1-9]\d{0,6})$/.exec(String(ref).trim().toUpperCase());
  const col = m ? [...m[1]].reduce((n, c) => n * 26 + c.charCodeAt(0) - 64, 0) - 1 : -1;
  const row = m ? Number(m[2]) - 1 : -1;
  if (!m || col > 16383 || row > 1048575) throw new Error(`"${ref}" is not a cell such as B2`);
  return { col, row, ref: m[1] + m[2] };
}

export function parseRange(range) {
  const [a, b = a] = String(range).split(':');
  const p = parseCell(a), q = parseCell(b);
  return { r1: Math.min(p.row, q.row), r2: Math.max(p.row, q.row), c1: Math.min(p.col, q.col), c2: Math.max(p.col, q.col) };
}

export const cellName = (row, col) => colName(col) + (row + 1);
export const inRange = ({ row, col }, r) => row >= r.r1 && row <= r.r2 && col >= r.c1 && col <= r.c2;

/** The day number that spreadsheets use for a date such as 2026-03-31. */
export function dateSerial(s, epoch1904 = false) {
  const [y, m, d] = s.split('-').map(Number);
  const t = Date.UTC(y, m - 1, d);
  const back = new Date(t);
  if (back.getUTCMonth() !== m - 1 || back.getUTCDate() !== d) throw new Error(`"${s}" is not a date`);
  return Math.round(t / 86400000) + 25569 - (epoch1904 ? 1462 : 0);
}
