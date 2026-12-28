import { h, plural } from './dom.js';
import { Grid } from './grid.js';
import { compareBooks, parseBook, sheetView } from './book.js';
import { cellName, parseCell } from '../cli/cells.mjs';

const WRITABLE = ['xlsx', 'xlsm', 'csv', 'tsv'];

export async function showSheet(root, bytes, ui, keep) {
  const book = parseBook(bytes, ui.type);
  const changed = keep?.book ? compareBooks(keep.book, book) : new Map();
  const total = [...changed.values()].reduce((n, m) => n + m.size, 0);
  let name = book.names.includes(keep?.name) ? keep.name : book.names[0];
  if (total && !changed.has(name)) name = [...changed.keys()][0];
  if (!name) throw new Error('This workbook has no sheets to show.');
  const at = h('b'), formula = h('output', { 'aria-label': 'Content of the cell' });
  const tabs = h('div', { class: 'tabs', role: 'tablist', 'aria-label': 'Sheets' });
  const saving = { busy: false };
  let view;
  const grid = new Grid({
    onSelect: (a, b) => {
      at.textContent = a.row === b.row && a.col === b.col ? cellName(a.row, a.col) : range(a, b);
      formula.textContent = view.input(a.row, a.col);
    },
    onEdit: async (edits) => {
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
    },
  });
  const range = (a, b) => `${cellName(Math.min(a.row, b.row), Math.min(a.col, b.col))}:${cellName(Math.max(a.row, b.row), Math.max(a.col, b.col))}`;
  const open = (next, kept) => {
    name = next;
    view = sheetView(book, name, WRITABLE.includes(ui.type));
    for (const t of tabs.children) t.setAttribute('aria-selected', String(t.dataset.name === name));
    grid.show(view, { changed: changed.get(name), keep: kept });
  };
  tabs.append(...book.names.map((n) => h('button', { type: 'button', role: 'tab', 'data-name': n, onclick: () => open(n) }, n + (changed.has(n) ? ' •' : ''))));
  root.replaceChildren(h('div', { class: 'sheet' }, h('div', { class: 'formula' }, at, formula), grid.el, book.names.length > 1 ? tabs : null));
  open(name, keep?.name === name ? keep.grid : undefined);

  let next = 0;
  const all = [...changed].flatMap(([sheet, cells]) => [...cells.keys()].map((c) => ({ sheet, ...parseCell(c) })));
  ui.tools(total ? h('button', { type: 'button', title: 'Go to the next changed cell', onclick: () => {
    const c = all[next++ % all.length];
    if (c.sheet !== name) open(c.sheet);
    grid.reveal(c);
    grid.select(c);
  } }, `${plural(total, 'changed cell')} ›`) : null);
  return {
    place: () => ({ where: `${book.plain ? '' : `${name}!`}${at.textContent}`, quote: '' }),
    keep: () => ({ name, grid: grid.keep(), book }),
    close: () => grid.close(),
  };
}
