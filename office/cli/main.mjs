// The tools of the Office plugin. Arguments come as JSON on standard input.
import { chmod, readFile, rename, rm, stat, writeFile } from 'node:fs/promises';
import { basename, dirname, extname, join, resolve } from 'node:path';
import { homedir } from 'node:os';
import * as XLSX from 'xlsx';
import { cellName, parseRange } from './cells.mjs';
import { editCsv } from './csv.mjs';
import { editPdf, formFields, readPdf } from './pdf.mjs';
import { editWorkbook, newWorkbook } from './sheet.mjs';
import { convert, convertCached, soffice } from './soffice.mjs';
import { docxFromMarkdown, readDocx, readPptx, replaceInDocx } from './word.mjs';

const MAX_FILE = 64 << 20;
const MAX_ROWS = 200;
const MAX_LOG = 60;
const MAX_PREVIEW = 5.5 * (1 << 20); // As base64 this still fits what a page action may return.

const SHEETS = ['xlsx', 'xlsm', 'xls', 'xlsb', 'ods', 'csv', 'tsv'];
const WRITABLE = ['xlsx', 'xlsm', 'csv', 'tsv'];

const full = (p) => { if (!p) throw new Error('path is required'); return resolve(p.replace(/^~(?=\/|$)/, homedir())); };
const ext = (p) => extname(p).slice(1).toLowerCase();
const clip = (s, n = 120) => { const one = String(s).replace(/\s+/g, ' '); return one.length > n ? `${one.slice(0, n)}…` : one; };

async function load(path, missing) {
  const info = await stat(path).catch((e) => { if (e.code !== 'ENOENT') throw e; });
  if (!info) { if (missing) return null; throw new Error(`${path} does not exist`); }
  if (!info.isFile()) throw new Error(`${path} is not a file`);
  if (info.size > MAX_FILE) throw new Error(`${path} is too large (${info.size >> 20} MB)`);
  return new Uint8Array(await readFile(path));
}

/** Writes next to the file and then takes its place, so nobody ever sees half a document. */
async function save(path, bytes) {
  const tmp = join(dirname(path), `.${basename(path)}.${process.pid}.tmp`);
  try {
    await writeFile(tmp, bytes);
    const mode = await stat(path).then((s) => s.mode, () => null);
    if (mode) await chmod(tmp, mode & 0o777);
    await rename(tmp, path);
  } finally {
    await rm(tmp, { force: true });
  }
}

function readSheets(bytes, type, { sheet, range }) {
  const book = XLSX.read(['csv', 'tsv'].includes(type) ? new TextDecoder().decode(bytes) : bytes, { type: ['csv', 'tsv'].includes(type) ? 'string' : 'array', cellFormula: true, cellNF: true, sheetStubs: true, raw: ['csv', 'tsv'].includes(type) });
  const size = (n) => book.Sheets[n]['!ref'] ?? 'empty';
  const name = sheet ? book.SheetNames.find((n) => n.toLowerCase() === sheet.toLowerCase()) : book.SheetNames.find((n) => book.Sheets[n]['!ref']) ?? book.SheetNames[0];
  if (!name) throw new Error(`there is no sheet "${sheet}"; the sheets are: ${book.SheetNames.join(', ')}`);
  const out = [`Sheets: ${book.SheetNames.map((n) => `${n} (${size(n)})`).join(', ')}`, `Showing ${name}${range ? `!${range}` : ''}. Cells are separated by tabs; {=…} is the formula of the value before it.`];
  const ws = book.Sheets[name];
  if (!ws['!ref']) return out.concat('(empty)').join('\n');
  const r = parseRange(range || ws['!ref']);
  const cols = Array.from({ length: Math.min(r.c2 - r.c1 + 1, 100) }, (_, i) => r.c1 + i);
  out.push(`\t${cols.map((c) => cellName(0, c).replace(/\d+$/, '')).join('\t')}`);
  const last = Math.min(r.r2, r.r1 + MAX_ROWS - 1);
  for (let row = r.r1; row <= last; row++) {
    const cells = cols.map((c) => { const x = ws[cellName(row, c)]; return x ? clip(x.w ?? x.v ?? '', 300) + (x.f ? ` {=${x.f}}` : '') : ''; });
    if (cells.some(Boolean)) out.push(`${row + 1}\t${cells.join('\t').trimEnd()}`);
  }
  if (last < r.r2) out.push(`(rows ${last + 2} to ${r.r2 + 1} are left out; ask for them with range)`);
  if (r.c2 - r.c1 >= 100) out.push('(only the first 100 columns are shown)');
  return out.join('\n');
}

async function read(args) {
  const path = full(args.path), type = ext(path), bytes = await load(path);
  if (SHEETS.includes(type)) return readSheets(bytes, type, args);
  if (type === 'docx') return readDocx(bytes);
  if (type === 'pptx') return readPptx(bytes);
  if (type === 'pdf') {
    const { text, empty } = await readPdf(bytes, args.pages);
    const notes = [];
    if (empty.length) notes.push(`[Pages without text: ${empty.join(', ')}. To look at one, run: pdftoppm -r 100 -png -f N -l N '${path}' page   and open the picture with read.]`);
    const fields = await formFields(bytes).catch(() => []);
    if (fields.length) notes.push(`[Form fields]\n${fields.map((f) => `${f.name} (${f.type}${f.options ? `: ${f.options.join(' / ')}` : ''}) = ${JSON.stringify(f.value)}`).join('\n')}`);
    return [text, ...notes].join('\n\n');
  }
  if (['doc', 'odt', 'rtf'].includes(type)) return readDocx(await convert(bytes, type, 'docx'));
  if (['ppt', 'odp'].includes(type)) return readPptx(await convert(bytes, type, 'pptx'));
  throw new Error(`.${type} files cannot be read with this tool`);
}

const known = (what, o, names) => {
  const odd = Object.keys(o).filter((k) => !names.includes(k));
  if (odd.length) throw new Error(`${what} has no "${odd.join('", "')}"; it takes ${names.join(', ')}`);
};

/** Checks a request, so that nothing in it is quietly left out, and gives its sheet to the parts that name none. */
function sheetRequest({ sheet, ...args }) {
  known('sheet_edit', args, ['path', 'edits', 'append_rows', 'add_sheets']);
  for (const e of args.edits ?? []) known('an edit', e, ['sheet', 'cell', 'value', 'formula', 'format', 'bold']);
  for (const a of args.append_rows ?? []) known('append_rows', a, ['sheet', 'rows']);
  if (!sheet) return args;
  const on = (list) => list?.map((x) => ({ ...x, sheet: x.sheet ?? sheet }));
  return { ...args, edits: on(args.edits), append_rows: on(args.append_rows) };
}

async function editSheet(args) {
  const path = full(args.path), type = ext(path);
  if (!WRITABLE.includes(type)) throw new Error(`.${type} files cannot be edited; use office_export to make an .xlsx copy first`);
  if (!args.edits?.length && !args.append_rows?.length && !args.add_sheets?.length) throw new Error('nothing to do: give edits, append_rows, or add_sheets');
  const old = await load(path, true);
  if (type === 'csv' || type === 'tsv') {
    const { text, log } = editCsv(old ? new TextDecoder('utf-8', { ignoreBOM: true }).decode(old) : '', args, type === 'tsv');
    await save(path, new TextEncoder().encode(text));
    return { log, notes: [] };
  }
  if (!old && type === 'xlsm') throw new Error('a new workbook has no macros; name it .xlsx');
  let request = args;
  if (!old) request = { ...args, add_sheets: [] };
  const book = editWorkbook(old ?? newWorkbook(args.add_sheets?.length ? args.add_sheets : ['Sheet1']), request);
  const notes = [];
  if (book.log.some((l) => l.cell) && book.dropResults()) {
    let missing = -1;
    if (soffice()) {
      try { missing = book.fillResults(await convert(book.bytes(), 'xlsx', 'xlsx')); } catch { /* left to Excel, as below */ }
    }
    if (missing) notes.push(missing < 0 ? 'Formula results are worked out when the file is opened in Excel. Until then the preview shows the formulas.' : `${missing} formulas could not be worked out here; Excel does it when the file is opened.`);
  }
  await save(path, book.bytes());
  if (book.log.some((l) => l.after?.startsWith('='))) {
    const now = XLSX.read(book.bytes(), { type: 'array' });
    for (const l of book.log) if (l.after?.startsWith('=')) l.result = now.Sheets[l.sheet]?.[l.cell]?.w;
  }
  return { log: book.log, notes };
}

function describe({ log, notes }) {
  const lines = log.slice(0, MAX_LOG).flatMap((l) => {
    const at = [l.sheet, l.cell].filter(Boolean).join('!');
    if (l.note) return [`+${at}: ${l.note}`];
    return [...(l.before ? [`-${at}: ${clip(l.before)}`] : []), `+${at}: ${l.after ? clip(l.after) : '(empty)'}${l.result != null ? ` → ${clip(l.result)}` : ''}`];
  });
  if (log.length > MAX_LOG) lines.push(` … and ${log.length - MAX_LOG} more`);
  if (!log.length) lines.push(' No cell changed.');
  return [...lines, ...notes.map((n) => ` ${n}`)].join('\n');
}

async function editWord({ path: p, replace, markdown }) {
  const path = full(p);
  if (ext(path) !== 'docx') throw new Error('only .docx files can be written');
  if (Boolean(replace?.length) === Boolean(markdown)) throw new Error('give either replace, to change a document, or markdown, to create one');
  const old = await load(path, true);
  if (markdown) {
    if (old) throw new Error(`${path} exists; change it with replace, or choose another name`);
    await save(path, await docxFromMarkdown(markdown));
    return `+Created ${basename(path)}`;
  }
  if (!old) throw new Error(`${path} does not exist`);
  const { bytes, log } = replaceInDocx(old, replace);
  await save(path, bytes);
  return log.map((l) => `-${clip(l.find)}\n+${clip(l.replace) || '(removed)'}${l.count > 1 ? `  (${l.count} times)` : ''}`).join('\n');
}

async function changePdf(args) {
  const path = full(args.path);
  if (ext(path) !== 'pdf') throw new Error('path must end in .pdf');
  const inputs = args.inputs?.length ? args.inputs.map(full) : [path];
  const { bytes, done } = await editPdf(args.operation, await Promise.all(inputs.map((i) => load(i))), args);
  await save(path, bytes);
  return `+${basename(path)}: ${done}`;
}

async function exportAs({ input, path: p }) {
  const from = full(input), path = full(p), to = ext(path);
  if (from === path) throw new Error('path must differ from input');
  const bytes = await load(from);
  if (SHEETS.includes(ext(from)) && ['csv', 'tsv'].includes(to)) {
    const book = XLSX.read(bytes, { type: 'array' });
    await save(path, new TextEncoder().encode(XLSX.utils.sheet_to_csv(book.Sheets[book.SheetNames[0]], { FS: to === 'tsv' ? '\t' : ',' })));
    return `+${basename(path)}: the first sheet of ${basename(from)}`;
  }
  if (!['pdf', 'docx', 'xlsx', 'pptx', 'odt', 'ods', 'odp'].includes(to)) throw new Error(`cannot export to .${to}`);
  await save(path, await convert(bytes, ext(from), to));
  return `+${basename(path)}: made from ${basename(from)}`;
}

/** Chaski opens the file that this names; here it is only checked. */
async function show({ path: p }) {
  const path = full(p), info = await stat(path).catch(() => null);
  if (!info?.isFile()) throw new Error(`there is no file ${path}`);
  if (![...SHEETS, 'pdf', 'docx', 'doc', 'odt', 'rtf', 'pptx', 'ppt', 'odp'].includes(ext(path))) throw new Error(`.${ext(path)} files cannot be shown beside the chat`);
  return `${basename(path)} is open beside the chat. On a phone the user opens it from a link in your answer.`;
}

/** What the page shows for files that it cannot draw itself: a PDF, or else the text. */
async function preview({ path }) {
  const type = ext(path), bytes = await load(path);
  let why = 'Install LibreOffice on the server to see the pages as they are.';
  if (soffice()) {
    try {
      const pdf = await convertCached(bytes, type, 'pdf');
      if (pdf.length <= MAX_PREVIEW) return JSON.stringify({ pdf: Buffer.from(pdf).toString('base64') });
      why = 'The pages are too large to show here.';
    } catch (e) {
      why = `The pages could not be drawn: ${e.message}.`;
    }
  }
  const text = type === 'pptx' ? readPptx(bytes) : type === 'docx' ? readDocx(bytes) : '';
  return JSON.stringify({ text, why });
}

const COMMANDS = {
  read,
  sheet: async (a) => describe(await editSheet(sheetRequest(a))),
  word: editWord,
  pdf: changePdf,
  export: exportAs,
  show,
  preview,
  cells: async (a) => describe(await editSheet({ path: a.path, edits: a.edits })),
};

let input = '';
for await (const chunk of process.stdin) input += chunk;
try {
  const run = COMMANDS[process.argv[2]];
  if (!run) throw new Error(`unknown command ${process.argv[2]}`);
  process.stdout.write(`${await run(JSON.parse(input || '{}'))}\n`);
} catch (e) {
  process.stderr.write(`${e.message}\n`);
  process.exitCode = 1;
}
