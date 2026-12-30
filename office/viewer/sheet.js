import { bindShortcuts, findControl } from './controls.js';
import { h, plural } from './dom.js';
import { Grid } from './grid.js';
import { compareBooks, parseBook, sheetView } from './book.js';
import { cellName, parseCell } from '../cli/cells.mjs';

const WRITABLE = ['xlsx', 'xlsm', 'ods', 'ots', 'csv', 'tsv'];

export async function showSheet(root, bytes, ui, keep) {
  const book = parseBook(bytes, ui.type);
  const editable = WRITABLE.includes(ui.type);
  const changed = keep?.book ? compareBooks(keep.book, book) : new Map();
  const total = [...changed.values()].reduce((n, m) => n + m.size, 0);
  let name = book.names.includes(keep?.name) ? keep.name : book.names[0];
  if (total && !changed.has(name)) name = [...changed.keys()][0];
  if (!name) throw new Error('This workbook has no sheets to show.');

  const at = h('input', {
    class: 'cell-ref',
    'aria-label': 'Cell or range',
    title: 'Type a cell (e.g. D50 or Sheet2!B4) and press Enter',
    onkeydown: (e) => {
      if (e.key === 'Enter') { e.preventDefault(); jumpTo(at.value); }
      else if (e.key === 'Escape') { e.preventDefault(); syncRef(); grid.el.focus(); }
    },
    onblur: () => syncRef(),
  });
  const formula = h('input', {
    class: 'formula-input',
    'aria-label': 'Content of the cell',
    placeholder: editable ? 'Type a value or =formula…' : '',
    readOnly: !editable,
    onkeydown: (e) => {
      if (e.isComposing) return;
      if (e.key === 'Enter') {
        e.preventDefault();
        commitFormula();
        const to = { row: grid.a.row + 1, col: grid.a.col };
        grid.reveal(to);
        grid.select(to);
        grid.el.focus();
      } else if (e.key === 'Escape') {
        e.preventDefault();
        formula.value = view.input(grid.a.row, grid.a.col);
        saveBtn.hidden = true;
        grid.el.focus();
      }
    },
    oninput: () => {
      if (!editable) return;
      const dirty = formula.value !== view.input(grid.a.row, grid.a.col);
      saveBtn.hidden = !dirty;
    },
  });
  const saveBtn = h('button', {
    type: 'button',
    class: 'icon-btn formula-save',
    'aria-label': 'Save cell',
    title: 'Save (Enter)',
    hidden: true,
    onpointerdown: (e) => { e.preventDefault(); commitFormula(); grid.el.focus(); },
  }, '✓');

  const tabs = h('div', { class: 'tabs', role: 'tablist', 'aria-label': 'Sheets' });
  const stats = h('span', { class: 'sheet-stats', 'aria-live': 'polite' });
  const saving = { busy: false };
  let view, currentRef = 'A1';

  const commitFormula = () => {
    if (!editable) return;
    const was = view.input(grid.a.row, grid.a.col);
    saveBtn.hidden = true;
    if (formula.value === was) return;
    void saveEdits([{ cell: cellName(grid.a.row, grid.a.col), ...view.parse(formula.value) }]);
  };

  const saveEdits = async (edits) => {
    if (!edits.length) return;
    if (saving.busy) { ui.note('The last change is still being saved. Try again in a moment.'); return; }
    saving.busy = true;
    ui.note('Saving…');
    try {
      await ui.save('office_set_cells', { edits: edits.map((e) => ({ ...e, ...(book.plain ? {} : { sheet: name }) })) });
      ui.note('');
    } catch (e) {
      ui.note(e.message, true);
    } finally {
      saving.busy = false;
    }
  };

  const syncRef = () => { at.value = currentRef; };
  const range = (a, b) => `${cellName(Math.min(a.row, b.row), Math.min(a.col, b.col))}:${cellName(Math.max(a.row, b.row), Math.max(a.col, b.col))}`;

  const fmtNum = (n) => {
    if (!Number.isFinite(n)) return String(n);
    return Math.abs(n) >= 1000 || Number.isInteger(n)
      ? n.toLocaleString(undefined, { maximumFractionDigits: 2 })
      : n.toLocaleString(undefined, { maximumFractionDigits: 4 });
  };

  const updateStats = (a, b) => {
    const r1 = Math.min(a.row, b.row), r2 = Math.min(Math.max(a.row, b.row), view.rows - 1);
    const c1 = Math.min(a.col, b.col), c2 = Math.min(Math.max(a.col, b.col), view.cols - 1);
    if (r1 === r2 && c1 === c2) { stats.textContent = ''; return; }
    let count = 0, numCount = 0, sum = 0;
    const cap = 5000;
    for (let r = r1; r <= r2 && count < cap; r++) {
      for (let c = c1; c <= c2 && count < cap; c++) {
        if (view.covered(r, c)) continue;
        const cell = view.cell(r, c);
        if (!cell || cell.text === '') continue;
        count++;
        const raw = book.sheets[name][cellName(r, c)];
        if (raw && raw.t === 'n' && typeof raw.v === 'number') { numCount++; sum += raw.v; }
      }
    }
    if (!count) { stats.textContent = ''; return; }
    const parts = [`Count: ${count.toLocaleString()}`];
    if (numCount > 0) {
      parts.push(`Sum: ${fmtNum(sum)}`);
      parts.push(`Avg: ${fmtNum(sum / numCount)}`);
    }
    stats.textContent = parts.join(' · ');
  };

  const toggleBold = () => {
    if (!editable || book.plain) return;
    const [r1, r2, c1, c2] = grid.box();
    const coords = [];
    for (let r = r1; r <= Math.min(r2, Math.max(view.rows - 1, r1)); r++) {
      for (let c = c1; c <= Math.min(c2, Math.max(view.cols - 1, c1)); c++) {
        if (!view.covered(r, c)) coords.push({ r, c, cell: cellName(r, c) });
      }
    }
    if (!coords.length) return;
    const allBold = coords.every(({ cell }) => Boolean(book.sheets[name][cell]?.s?.bold));
    const edits = coords.map(({ cell }) => ({ cell, bold: !allBold }));
    void saveEdits(edits);
  };

  const grid = new Grid({
    onSelect: (a, b) => {
      currentRef = a.row === b.row && a.col === b.col ? cellName(a.row, a.col) : range(a, b);
      syncRef();
      formula.value = view.input(a.row, a.col);
      saveBtn.hidden = true;
      updateStats(a, b);
    },
    onEdit: saveEdits,
    onBold: toggleBold,
  });

  const jumpTo = (raw) => {
    const s = raw.trim();
    if (!s) { syncRef(); return; }
    let targetSheet = name, ref = s;
    if (s.includes('!')) {
      const idx = s.lastIndexOf('!');
      const maybe = s.slice(0, idx).replace(/^'|'$/g, '');
      const hit = book.names.find((n) => n.toLowerCase() === maybe.toLowerCase());
      if (hit) targetSheet = hit;
      ref = s.slice(idx + 1);
    }
    try {
      const pos = parseCell(ref.split(':')[0].toUpperCase());
      if (targetSheet !== name) open(targetSheet);
      grid.reveal(pos);
      grid.select(pos);
      grid.el.focus();
    } catch {
      ui.note(`Could not jump to “${s}”. Try a cell like B12.`);
      syncRef();
    }
  };

  const open = (next, kept) => {
    name = next;
    view = sheetView(book, name, editable);
    for (const t of tabs.children) t.setAttribute('aria-selected', String(t.dataset.name === name));
    grid.show(view, { changed: changed.get(name), keep: kept });
  };

  // Search across all sheets in the workbook.
  let matches = [], matchAt = 0, lastQuery = '';
  const findUI = findControl({
    placeholder: 'Find',
    label: 'Find in workbook',
    onStep: (dir) => {
      if (!matches.length) return;
      matchAt = (matchAt + dir + matches.length) % matches.length;
      goMatch();
    },
    onSearch: (raw, dir = 1) => {
      const q = raw.trim().toLowerCase();
      if (!q) { lastQuery = ''; matches = []; matchAt = 0; findUI.setStatus(0, 0); grid.setHighlight(null); ui.note(''); return; }
      if (q === lastQuery && matches.length) {
        matchAt = (matchAt + dir + matches.length) % matches.length;
        goMatch();
        return;
      }
      lastQuery = q;
      matches = [];
      for (const sName of book.names) {
        const ws = book.sheets[sName];
        for (const k of Object.keys(ws)) {
          if (k[0] === '!') continue;
          const c = ws[k];
          const text = String(c?.w ?? c?.v ?? '').toLowerCase();
          const form = c?.f ? `=${c.f}`.toLowerCase() : '';
          if (text.includes(q) || form.includes(q)) {
            try { matches.push({ sheet: sName, ...parseCell(k) }); } catch { /* ignore */ }
          }
        }
      }
      if (!matches.length) {
        findUI.setStatus(0, 0);
        grid.setHighlight(null);
        ui.note(`“${raw.trim()}” was not found.`);
        return;
      }
      ui.note('');
      const onCurrent = matches.findIndex((m) => m.sheet === name);
      matchAt = onCurrent >= 0 ? onCurrent : 0;
      goMatch();
    },
  });
  const goMatch = () => {
    const m = matches[matchAt];
    if (!m) return;
    if (m.sheet !== name) open(m.sheet);
    grid.setHighlight({ row: m.row, col: m.col });
    grid.reveal(m);
    grid.select(m);
    findUI.setStatus(matchAt, matches.length);
  };

  tabs.append(...book.names.map((n) => h('button', { type: 'button', role: 'tab', 'data-name': n, onclick: () => open(n) }, n + (changed.has(n) ? ' •' : ''))));
  const footer = h('div', { class: 'sheet-footer' },
    book.names.length > 1 ? tabs : null,
    h('span', { class: 'grow' }),
    stats,
  );
  const changesPanel = h('div', { class: 'outline-panel changes-panel', role: 'region', 'aria-label': 'Changed cells', hidden: true });
  const bodyWrap = h('div', { class: 'sheet-body' }, grid.el, changesPanel);
  root.replaceChildren(h('div', { class: 'sheet' }, h('div', { class: 'formula' }, at, formula, saveBtn), bodyWrap, footer));
  open(name, keep?.name === name ? keep.grid : undefined);

  let next = 0, showChanges = false;
  const all = [...changed].flatMap(([sheet, cells]) => [...cells.entries()].map(([c, was]) => ({ sheet, cell: c, was, now: (book.sheets[sheet][c]?.w ?? String(book.sheets[sheet][c]?.v ?? '')), ...parseCell(c) })));
  if (all.length) {
    changesPanel.append(h('div', { class: 'panel-head' }, h('strong', { text: `${plural(total, 'change')}` })));
    for (const item of all.slice(0, 200)) {
      changesPanel.append(h('button', {
        type: 'button',
        class: 'outline-item change-item',
        title: `Jump to ${item.sheet}!${item.cell}`,
        onclick: () => {
          if (item.sheet !== name) open(item.sheet);
          grid.reveal(item);
          grid.select(item);
        },
      }, `${item.sheet}!${item.cell}: ${item.was || '(empty)'} → ${item.now || '(empty)'}`));
    }
  }
  const boldBtn = editable && !book.plain && h('button', { type: 'button', class: 'icon-btn', title: 'Toggle bold (Ctrl+B)', 'aria-label': 'Bold', onclick: toggleBold }, h('b', { text: 'B' }));
  const clearBtn = editable && h('button', { type: 'button', title: 'Clear selected cells (Delete)', 'aria-label': 'Clear cells', onclick: () => grid.clear() }, 'Clear');
  const changesBtn = total ? h('button', {
    type: 'button',
    title: 'Jump to the next changed cell',
    onclick: () => {
      const c = all[next++ % all.length];
      if (c.sheet !== name) open(c.sheet);
      grid.reveal(c);
      grid.select(c);
    },
  }, `${plural(total, 'changed cell')} ›`) : null;
  const diffToggle = total ? h('button', {
    type: 'button',
    'aria-pressed': 'false',
    title: 'Show list of changed cells',
    onclick: () => {
      showChanges = !showChanges;
      changesPanel.hidden = !showChanges;
      diffToggle.setAttribute('aria-pressed', String(showChanges));
    },
  }, 'Changes') : null;

  const unbind = bindShortcuts({ onFind: () => findUI.focus() });

  ui.tools(
    changesBtn,
    diffToggle,
    boldBtn || null,
    clearBtn || null,
    findUI.el,
  );
  return {
    place: () => ({ where: `${book.plain ? '' : `${name}!`}${currentRef}`, quote: '' }),
    keep: () => ({ name, grid: grid.keep(), book }),
    close: () => { unbind(); grid.close(); },
  };
}
