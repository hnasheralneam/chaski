import { h } from './dom.js';
import { showDeckHtml } from './deck.js';
import { showPdf } from './pdf.js';
import { showSheet } from './sheet.js';
import { showSlides } from './slides.js';
import { showWord } from './word.js';

const chaski = window.chaski;
const $ = (id) => document.getElementById(id);
const SHEETS = ['xlsx', 'xlsm', 'xlsb', 'xls', 'ods', 'ots', 'csv', 'tsv'];

const FORMATS = ['PDF', 'Word', 'Excel & CSV', 'HTML Decks', 'PowerPoint', 'OpenDocument'];

const SECTIONS = [
  {
    heading: 'With a file you already have',
    items: [
      ['Summarize a PDF', 'Key points, dates, decisions, and amounts with page numbers', 'Summarize the PDF I attach: the main points, decisions, dates, and amounts, each with its page.'],
      ['Clean up a spreadsheet', 'Fix inconsistent names & dates, spot duplicates, tidy columns', 'Clean up the spreadsheet I attach: fix inconsistent names and dates, mark duplicates, and tell me what you changed.'],
      ['Compare two versions', 'List every change that actually matters between two files', 'Compare the two documents I attach and list every difference that matters.'],
      ['Fill out a PDF form', 'Type your answers in chat and get the completed PDF back', 'Help me fill out the PDF form I attach. Ask me for each field you need.'],
    ],
  },
  {
    heading: 'Create something new',
    items: [
      ['Make an interactive deck', 'Custom HTML/CSS/SVG slides with charts, themes & Presenter Mode', 'Make an interactive presentation (.deck.html) of about eight slides, with a strong visual theme, custom SVG diagrams/charts, and speaker notes, about:\n'],
      ['Turn notes into a Word document', 'Structured headings, bullets, and tables ready to share', 'Turn these notes into a well-structured Word document:\n'],
      ['Build a budget spreadsheet', 'Ready-to-use workbook with real formulas and totals', 'Create an Excel budget spreadsheet with formulas and totals for:\n'],
    ],
  },
];

let shown = null; // { view, bytes, file }
let before = null; // the bytes of the version before the last change
let asBefore = false;
let turn = 0;
let previewing = false;
let lastTools = [];
let capsPromise = null;

function getCapabilities() {
  if (!capsPromise) {
    capsPromise = chaski.call('office_capabilities').catch(() => null);
  }
  return capsPromise;
}

function warnMissing(caps, need) {
  if (!caps || !Array.isArray(caps.missing) || !caps.missing.length) return;
  const hit = caps.missing.filter((m) => !need || need.includes(m.id));
  if (!hit.length) return;
  const msg = hit.map((m) => `${m.name} is not installed (${m.reason}; install: ${m.install})`).join(' · ');
  note(msg);
}

const note = (text, error = false) => { $('note').textContent = text; $('note').hidden = !text; $('note').classList.toggle('error', error); };
const typeOf = (file) => {
  const lower = file.name.toLowerCase();
  if (lower.endsWith('.deck.html')) return 'deck.html';
  return lower.split('.').pop();
};

function empty(...children) { $('bar').hidden = true; $('view').replaceChildren(h('div', { id: 'empty', role: 'status' }, ...children)); }

function cookie(lobes, depth, points = 96) {
  const at = (i) => {
    const a = (i / points) * 2 * Math.PI;
    const r = 48 * (1 - depth + depth * Math.cos(lobes * a));
    return `${(50 + r * Math.sin(a)).toFixed(2)} ${(50 - r * Math.cos(a)).toFixed(2)}`;
  };
  return `M${Array.from({ length: points }, (_, i) => at(i)).join('L')}Z`;
}

const MORPHS = [cookie(8, 0.09), cookie(5, 0.1), cookie(2, 0.14), cookie(4, 0.13), cookie(12, 0.06)];
const MORPH_LOOP = [...MORPHS, MORPHS[0]].join(';');
const MORPH_EASE = MORPHS.map(() => '0.38 0 0.22 1').join(';');
const REDUCED_MOTION = matchMedia('(prefers-reduced-motion: reduce)');

/** The app's expressive morphing shape loader, matching web/src/components/Shapes.tsx. */
function shapeLoader(size = 48, label) {
  const ns = 'http://www.w3.org/2000/svg';
  const svg = document.createElementNS(ns, 'svg');
  svg.setAttribute('class', 'shape-loader');
  svg.setAttribute('viewBox', '0 0 100 100');
  svg.setAttribute('width', String(size));
  svg.setAttribute('height', String(size));
  if (label) {
    svg.setAttribute('role', 'progressbar');
    svg.setAttribute('aria-label', label);
  } else {
    svg.setAttribute('aria-hidden', 'true');
  }
  const path = document.createElementNS(ns, 'path');
  path.setAttribute('d', MORPHS[0]);
  if (!REDUCED_MOTION.matches) {
    const anim = document.createElementNS(ns, 'animate');
    anim.setAttribute('attributeName', 'd');
    anim.setAttribute('values', MORPH_LOOP);
    anim.setAttribute('dur', '3.6s');
    anim.setAttribute('repeatCount', 'indefinite');
    anim.setAttribute('calcMode', 'spline');
    anim.setAttribute('keySplines', MORPH_EASE);
    path.append(anim);
  }
  svg.append(path);
  return svg;
}

function loadingEl(label = 'Loading…') {
  return h('div', { class: 'loading-state', role: 'status' },
    shapeLoader(48, label),
    h('span', { text: label }),
  );
}

/** A document icon on the app's cookie shape. */
function shape() {
  const el = h('div', { class: 'shape', 'aria-hidden': 'true' });
  const svg = document.createElementNS('http://www.w3.org/2000/svg', 'svg'), path = document.createElementNS('http://www.w3.org/2000/svg', 'path');
  svg.setAttribute('viewBox', '0 0 24 24');
  path.setAttribute('d', 'M8 16h8v2H8zm0-4h8v2H8zm6-10H6c-1.1 0-2 .9-2 2v16c0 1.1.89 2 1.99 2H18c1.1 0 2-.9 2-2V8zm4 18H6V4h7v5h5z');
  svg.append(path);
  el.append(svg);
  return el;
}

function welcome() {
  // The prompts need a file or topic, so they are drafts. Older versions of the app can only send them.
  const draft = (prompt, title) => (chaski.draft ?? chaski.openChat)(prompt, title);
  empty(
    shape(),
    h('h2', { text: 'Office documents' }),
    h('p', { class: 'lead', text: 'Attach a file to any message and click it to view and edit beside the chat — every change updates live and can be undone.' }),
    h('div', { class: 'formats', 'aria-label': 'Supported formats' }, ...FORMATS.map((f) => h('span', { class: 'chip', text: f }))),
    ...SECTIONS.map((s) => h('div', { class: 'section' },
      h('h3', { class: 'section-title', text: s.heading }),
      h('div', { class: 'tips' }, ...s.items.map(([title, desc, prompt]) => h('button', {
        type: 'button',
        'aria-label': title,
        onclick: () => draft(prompt, title),
      },
        h('span', { class: 'tip-text' },
          h('strong', { text: title }),
          h('span', { class: 'tip-desc', text: desc }),
        ),
      ))),
    )),
  );
  void getCapabilities().then((caps) => warnMissing(caps));
}

function ask() {
  const { where, quote } = shown.view.place();
  const place = [shown.file.name, where].filter(Boolean).join(', ');
  chaski.ask(quote ? `In ${place}:\n> ${quote.slice(0, 1500).replaceAll('\n', '\n> ')}\n\n` : `In ${place}: `);
}

function renderBar() {
  const compare = before && !SHEETS.includes(typeOf(chaski.file)) && h('button', { type: 'button', 'aria-pressed': String(asBefore), title: 'Show the version before the last change', onclick: () => { asBefore = !asBefore; void draw(); } }, 'Before');
  const busy = previewing && h('span', { class: 'loading-pill', role: 'status', title: 'Rendering full slide fidelity on server' },
    shapeLoader(16, 'Refining slides'),
    h('span', { text: 'Refining…' }),
  );
  $('bar').replaceChildren(...lastTools.filter(Boolean), h('span', { class: 'grow' }), ...(busy ? [busy] : []), ...(compare ? [compare] : []), h('button', { type: 'button', class: 'primary', onclick: ask }, 'Ask Chaski'));
  $('bar').hidden = false;
}

function tools(...extra) {
  lastTools = extra;
  renderBar();
}

function setPreviewing(on) {
  if (previewing === on) return;
  previewing = on;
  if (!$('bar').hidden) renderBar();
}

/**
 * Slides draw immediately in the browser so the panel opens without waiting for LibreOffice.
 * When LibreOffice is available on the server, the higher-fidelity PDF swaps in seamlessly once ready.
 */
async function showDeck(root, bytes, ui, keep, ctx) {
  let view;
  try {
    view = await showSlides(root, bytes, ui, keep);
  } catch {
    // If client-side parsing fails, fall back to waiting for the server preview with a loading animation.
    if (asBefore) throw new Error('This presentation is damaged or protected and cannot be shown.');
    root.replaceChildren(loadingEl('Rendering slides…'));
    const got = await chaski.call('office_preview').catch(() => ({}));
    if (!ctx.isCurrent()) return { place: () => ({ where: '', quote: '' }), keep: () => keep, close: () => {} };
    return showSlides(root, bytes, ui, keep, got.pdf && fromBase64(got.pdf));
  }
  if (!asBefore && ctx.isCurrent()) {
    setPreviewing(true);
    void chaski.call('office_preview').then(async (got) => {
      if (!ctx.isCurrent()) return;
      if (!got?.pdf) { setPreviewing(false); return; }
      const nextKeep = view.keep();
      const nextRoot = h('div', { style: { display: 'flex', flex: '1', minWidth: '0', minHeight: '0' } });
      const pdfBytes = fromBase64(got.pdf);
      let nextView;
      try {
        nextView = await showSlides(nextRoot, bytes, ui, nextKeep, pdfBytes);
      } catch {
        setPreviewing(false);
        return;
      }
      if (!ctx.isCurrent()) { nextView.close(); return; }
      setPreviewing(false);
      view.close();
      view = nextView;
      ctx.replace(nextRoot, nextView);
    }).catch(() => {
      if (ctx.isCurrent()) setPreviewing(false);
    });
  }
  return view;
}

const fromBase64 = (s) => Uint8Array.from(atob(s), (c) => c.charCodeAt(0));

/** Older formats are drawn by the server. */
async function showConverted(root, bytes, ui, keep) {
  if (asBefore) throw new Error('The earlier version of this kind of file cannot be shown.');
  root.replaceChildren(loadingEl('Converting document…'));
  const got = await chaski.call('office_preview');
  if (got.pdf) return showPdf(root, fromBase64(got.pdf), ['ppt', 'odp', 'otp'].includes(ui.type) ? { ...ui, unit: 'slide' } : ui, keep);
  ui.note(got.why);
  const text = h('div', { class: 'scroll text', tabindex: '0', text: got.text || 'There is nothing to show for this file.' });
  root.replaceChildren(text);
  ui.tools();
  return { place: () => ({ where: '', quote: String(getSelection()).trim() }), keep: () => undefined, close: () => {} };
}

async function draw() {
  const mine = ++turn, file = chaski.file, type = typeOf(file);
  const same = shown?.file.path === file.path;
  previewing = false;
  if (!same) { before = null; asBefore = false; note(''); if (!shown) empty(loadingEl('Opening…')); }
  try {
    const bytes = new Uint8Array(await chaski.readFile());
    if (mine !== turn) return;
    if (same && !equal(bytes, shown.bytes)) { before = shown.bytes; asBefore = false; }
    const root = h('div', { style: { display: 'flex', flex: '1', minWidth: '0', minHeight: '0' } });
    const kept = same ? shown.view.keep() : undefined;
    const ui = { type, note, tools: (...t) => { if (mine === turn) tools(...t); }, save: async (action, args) => { const r = await chaski.call(action, args); return r; } };
    const ctx = {
      isCurrent: () => mine === turn,
      replace: (nextRoot, nextView) => {
        if (mine !== turn) { nextView.close(); return; }
        $('view').replaceChildren(nextRoot);
        shown = { view: nextView, bytes, file };
      },
    };
    const old = shown;
    // Drawing needs the size of the window, so the new view goes in at once.
    $('view').replaceChildren(root);
    old?.view.close();
    shown = null;
    const view = type === 'pdf'
      ? await showPdf(root, asBefore ? before : bytes, ui, kept)
      : type === 'deck.html'
        ? await showDeckHtml(root, asBefore ? before : bytes, ui, kept)
        : SHEETS.includes(type)
          ? await showSheet(root, asBefore ? before : bytes, ui, kept)
          : type === 'docx'
            ? await showWord(root, asBefore ? before : bytes, ui, kept)
            : type === 'pptx'
              ? await showDeck(root, asBefore ? before : bytes, ui, kept, ctx)
              : await showConverted(root, asBefore ? before : bytes, ui, kept);
    if (mine !== turn) { view.close(); return; }
    shown = { view, bytes, file };
    if (type === 'deck.html') {
      void getCapabilities().then((caps) => { if (mine === turn && $('note').hidden) warnMissing(caps, ['chrome']); });
    } else if (['pptx', 'docx', 'odp', 'otp', 'odt', 'ott', 'ods', 'ots', 'odg', 'odf'].includes(type)) {
      void getCapabilities().then((caps) => { if (mine === turn && $('note').hidden) warnMissing(caps, ['libreoffice']); });
    }
  } catch (e) {
    if (mine !== turn) return;
    previewing = false;
    shown?.view.close();
    shown = null;
    empty(h('h2', { text: 'This file cannot be shown' }), e.message);
  }
}

const equal = (a, b) => a.length === b.length && a.every((x, i) => x === b[i]);

window.addEventListener('pagehide', () => { shown?.view.close(); shown = null; });

if (chaski.file) { chaski.onFile(() => void draw()); void draw(); } else welcome();
