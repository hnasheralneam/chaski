import { h } from './dom.js';
import { showPdf } from './pdf.js';
import { showSheet } from './sheet.js';
import { showWord } from './word.js';

const chaski = window.chaski;
const $ = (id) => document.getElementById(id);
const SHEETS = ['xlsx', 'xlsm', 'xlsb', 'xls', 'ods', 'csv', 'tsv'];
const TIPS = [
  ['Summarize a PDF', 'Summarize the PDF I attach: the main points, decisions, dates, and amounts, each with its page.'],
  ['Clean up a spreadsheet', 'Clean up the spreadsheet I attach: fix inconsistent names and dates, mark duplicates, and tell me what you changed.'],
  ['Compare two versions', 'Compare the two documents I attach and list every difference that matters.'],
  ['Turn notes into a Word document', 'Turn these notes into a well-structured Word document:\n'],
];

let shown = null; // { view, bytes, file }
let before = null; // the bytes of the version before the last change
let asBefore = false;
let turn = 0;

const note = (text, error = false) => { $('note').textContent = text; $('note').hidden = !text; $('note').classList.toggle('error', error); };
const typeOf = (file) => file.name.split('.').pop().toLowerCase();

function empty(...children) { $('bar').hidden = true; $('view').replaceChildren(h('div', { id: 'empty', role: 'status' }, ...children)); }

function welcome() {
  empty(
    h('h2', { text: 'Office documents' }),
    'Attach a PDF, Excel, Word, or PowerPoint file to a message and click it. It opens beside the chat and follows every change.',
    h('div', { class: 'tips' }, ...TIPS.map(([title, prompt]) => h('button', { type: 'button', onclick: () => chaski.openChat(prompt, title) }, title))),
  );
}

function ask() {
  const { where, quote } = shown.view.place();
  const place = [shown.file.name, where].filter(Boolean).join(', ');
  chaski.ask(quote ? `In ${place}:\n> ${quote.slice(0, 1500).replaceAll('\n', '\n> ')}\n\n` : `In ${place}: `);
}

function tools(...extra) {
  const compare = before && !SHEETS.includes(typeOf(chaski.file)) && h('button', { type: 'button', 'aria-pressed': String(asBefore), title: 'Show the version before the last change', onclick: () => { asBefore = !asBefore; void draw(); } }, 'Before');
  $('bar').replaceChildren(...extra.filter(Boolean), h('span', { class: 'grow' }), ...(compare ? [compare] : []), h('button', { type: 'button', class: 'primary', onclick: ask }, 'Ask Chaski'));
  $('bar').hidden = false;
}

/** Slides and older formats are drawn by the server. */
async function showConverted(root, bytes, ui, keep) {
  if (asBefore) throw new Error('The earlier version of this kind of file cannot be shown.');
  const got = await chaski.call('office_preview');
  if (got.pdf) return showPdf(root, Uint8Array.from(atob(got.pdf), (c) => c.charCodeAt(0)), ui, keep);
  ui.note(got.why);
  const text = h('div', { class: 'scroll text', tabindex: '0', text: got.text || 'There is nothing to show for this file.' });
  root.replaceChildren(text);
  ui.tools();
  return { place: () => ({ where: '', quote: String(getSelection()).trim() }), keep: () => undefined, close: () => {} };
}

async function draw() {
  const mine = ++turn, file = chaski.file, type = typeOf(file);
  const same = shown?.file.path === file.path;
  if (!same) { before = null; asBefore = false; note(''); if (!shown) empty('Opening…'); }
  try {
    const bytes = new Uint8Array(await chaski.readFile());
    if (mine !== turn) return;
    if (same && !equal(bytes, shown.bytes)) { before = shown.bytes; asBefore = false; }
    const root = h('div', { style: { display: 'flex', flex: '1', minWidth: '0', minHeight: '0' } });
    const kept = same ? shown.view.keep() : undefined;
    const ui = { type, note, tools: (...t) => { if (mine === turn) tools(...t); }, save: async (action, args) => { const r = await chaski.call(action, args); return r; } };
    const old = shown;
    // Drawing needs the size of the window, so the new view goes in at once.
    $('view').replaceChildren(root);
    old?.view.close();
    shown = null;
    const show = type === 'pdf' ? showPdf : SHEETS.includes(type) ? showSheet : type === 'docx' ? showWord : showConverted;
    const view = await show(root, asBefore ? before : bytes, ui, kept);
    if (mine !== turn) { view.close(); return; }
    shown = { view, bytes, file };
  } catch (e) {
    if (mine !== turn) return;
    shown?.view.close();
    shown = null;
    empty(h('h2', { text: 'This file cannot be shown' }), e.message);
  }
}

const equal = (a, b) => a.length === b.length && a.every((x, i) => x === b[i]);

if (chaski.file) { chaski.onFile(() => void draw()); void draw(); } else welcome();
