// Draws a sheet of any size: only the cells in the window exist.
import { h } from './dom.js';
import { cellName, colName } from '../cli/cells.mjs';

const ROW = 24, HEAD_W = 52, WIDTH = 88;
/** Browsers cannot scroll further than this, so very long sheets move faster than the bar. */
const MAX_HEIGHT = 8e6;

export class Grid {
  constructor({ onSelect, onEdit, onBold }) {
    this.onSelect = onSelect;
    this.onEdit = onEdit;
    this.onBold = onBold;
    this.size = h('div', { class: 'size' });
    this.layer = h('div');
    this.el = h('div', { class: 'grid', tabindex: '0', role: 'grid', 'aria-label': 'Cells' }, this.size, this.layer);
    this.el.addEventListener('scroll', () => this.draw());
    this.el.addEventListener('pointerdown', (e) => this.down(e));
    this.el.addEventListener('keydown', (e) => this.key(e));
    this.el.addEventListener('copy', (e) => this.copy(e));
    this.el.addEventListener('paste', (e) => this.paste(e));
    this.resized = new ResizeObserver(() => this.draw());
    this.resized.observe(this.el);
    this.a = this.b = { row: 0, col: 0 };
    this.highlight = null;
  }

  show(sheet, { changed = new Map(), keep } = {}) {
    this.stopEdit?.(false);
    this.sheet = sheet;
    this.changed = changed;
    this.rows = Math.max(sheet.rows + 20, 50);
    this.cols = Math.max(sheet.cols + 4, 12);
    this.left = [0];
    for (let c = 0; c < this.cols; c++) this.left.push(this.left[c] + (sheet.widths[c] ?? WIDTH));
    this.a = keep?.a ?? { row: 0, col: 0 };
    this.b = keep?.b ?? this.a;
    this.height = Math.min(this.rows * ROW, MAX_HEIGHT);
    Object.assign(this.size.style, { width: `${this.left[this.cols] + HEAD_W}px`, height: `${this.height + ROW}px` });
    this.el.setAttribute('aria-rowcount', this.rows);
    this.el.setAttribute('aria-colcount', this.cols);
    this.el.scrollTo(keep?.x ?? 0, keep?.y ?? 0);
    this.draw();
    this.onSelect(this.a, this.b);
  }

  /** The first row in the window. */
  top() {
    const room = this.height + ROW - this.el.clientHeight;
    if (this.rows * ROW <= MAX_HEIGHT || room <= 0) return this.el.scrollTop / ROW;
    return (this.el.scrollTop / room) * (this.rows - (this.el.clientHeight - ROW) / ROW);
  }

  draw() {
    if (!this.sheet) return;
    const { scrollLeft: x, scrollTop: y, clientWidth: w, clientHeight: hgt } = this.el;
    const top = this.top(), r1 = Math.floor(top), r2 = Math.min(this.rows - 1, Math.ceil(top + hgt / ROW));
    let c1 = 0;
    while (c1 < this.cols - 1 && this.left[c1 + 1] <= x) c1++;
    let c2 = c1;
    while (c2 < this.cols - 1 && this.left[c2 + 1] < x + w) c2++;
    const yOf = (row) => y + ROW + (row - top) * ROW;
    const [s1, s2, t1, t2] = this.box();
    const out = [];
    const cell = (row, col, wide = 1, tall = 1) => {
      const c = this.sheet.cell(row, col), name = cellName(row, col), old = this.changed.get(name);
      const picked = row >= s1 && row <= s2 && col >= t1 && col <= t2;
      const active = row === this.a.row && col === this.a.col;
      const hit = this.highlight && this.highlight.row === row && this.highlight.col === col;
      const el = h('div', {
        class: ['cell', c?.kind, old !== undefined && 'changed', hit && 'found', picked && !(s1 === s2 && t1 === t2) && 'in', active && 'active'].filter(Boolean).join(' '),
        role: 'gridcell', 'aria-colindex': col + 1, 'aria-selected': picked ? 'true' : undefined, id: active ? 'active-cell' : undefined,
        title: old !== undefined ? `Was: ${old || '(empty)'}` : undefined,
        style: { left: `${this.left[col] + HEAD_W}px`, top: `${yOf(row)}px`, width: `${this.left[Math.min(col + wide, this.cols)] - this.left[col]}px`, height: `${tall * ROW}px` },
        text: c?.text ?? '',
      });
      return el;
    };
    for (let row = r1; row <= r2; row++) {
      const line = h('div', { role: 'row', 'aria-rowindex': row + 1 });
      for (let col = c1; col <= c2; col++) if (!this.sheet.covered(row, col)) line.append(cell(row, col));
      out.push(line);
    }
    for (const m of this.sheet.merges) {
      if (m.r2 >= r1 && m.r1 <= r2 && m.c2 >= c1 && m.c1 <= c2) out.push(cell(m.r1, m.c1, m.c2 - m.c1 + 1, m.r2 - m.r1 + 1));
    }
    const head = (text, left, topAt, width, extra = '') => h('div', { class: `head ${extra}`, 'aria-hidden': 'true', style: { left: `${left}px`, top: `${topAt}px`, width: `${width}px`, height: `${ROW}px` }, text });
    for (let col = c1; col <= c2; col++) out.push(head(colName(col), this.left[col] + HEAD_W, y, this.left[col + 1] - this.left[col]));
    for (let row = r1; row <= r2; row++) out.push(head(String(row + 1), x, yOf(row), HEAD_W));
    out.push(head('', x, y, HEAD_W, 'corner'));
    this.layer.replaceChildren(...out);
    this.el.setAttribute('aria-activedescendant', 'active-cell');
  }

  box() { const { a, b } = this; return [Math.min(a.row, b.row), Math.max(a.row, b.row), Math.min(a.col, b.col), Math.max(a.col, b.col)]; }

  at(e) {
    const r = this.el.getBoundingClientRect();
    const px = e.clientX - r.left, py = e.clientY - r.top;
    if (px > this.el.clientWidth || py > this.el.clientHeight) return null; // the scroll bar
    const x = px + this.el.scrollLeft - HEAD_W;
    let col = 0;
    while (col < this.cols - 1 && this.left[col + 1] <= x) col++;
    return { row: Math.min(this.rows - 1, Math.max(0, Math.floor(this.top() + (py - ROW) / ROW))), col, onRow: px < HEAD_W, onCol: py < ROW };
  }

  select(a, b = a) {
    this.a = this.sheet.origin(a);
    this.b = b;
    this.draw();
    this.onSelect(this.a, this.b);
  }

  setHighlight(pos) {
    this.highlight = pos;
    this.draw();
  }

  down(e) {
    if (e.target.tagName === 'INPUT' || e.button) return;
    const p = this.at(e);
    if (!p) return;
    if (p.onRow || p.onCol) {
      const lastRow = Math.max(0, this.sheet.rows - 1), lastCol = Math.max(0, this.sheet.cols - 1);
      this.select(p.onRow && p.onCol ? { row: 0, col: 0 } : p.onRow ? { row: p.row, col: 0 } : { row: 0, col: p.col }, p.onRow && p.onCol ? { row: lastRow, col: lastCol } : p.onRow ? { row: p.row, col: lastCol } : { row: lastRow, col: p.col });
      return;
    }
    // Drawing replaces the cells, so the browser never sees two clicks on the same one.
    const again = !e.shiftKey && this.last && e.timeStamp - this.last.time < 450 && p.row === this.last.row && p.col === this.last.col;
    this.last = again ? null : { row: p.row, col: p.col, time: e.timeStamp };
    if (e.shiftKey) this.select(this.a, p); else this.select(p);
    if (again) { addEventListener('pointerup', () => this.edit(), { once: true }); return; }
    if (e.pointerType === 'touch') return; // a finger scrolls
    const move = (m) => { const q = this.at(m); if (q) this.select(this.a, q); };
    const up = () => { removeEventListener('pointermove', move); removeEventListener('pointerup', up); };
    addEventListener('pointermove', move);
    addEventListener('pointerup', up);
  }

  key(e) {
    if (e.target.tagName === 'INPUT') return;
    const mod = e.ctrlKey || e.metaKey;
    if (mod && e.key.toLowerCase() === 'b' && this.onBold) { e.preventDefault(); this.onBold(); return; }
    const page = Math.max(1, Math.floor(this.el.clientHeight / ROW) - 2);
    const step = { ArrowUp: [-1, 0], ArrowDown: [1, 0], ArrowLeft: [0, -1], ArrowRight: [0, 1], PageUp: [-page, 0], PageDown: [page, 0] }[e.key];
    if (step) {
      e.preventDefault();
      const from = e.shiftKey ? this.b : this.a;
      const to = { row: Math.min(this.rows - 1, Math.max(0, from.row + step[0])), col: Math.min(this.cols - 1, Math.max(0, from.col + step[1])) };
      this.reveal(to);
      if (e.shiftKey) this.select(this.a, to); else this.select(to);
    } else if (e.key === 'Home') {
      e.preventDefault();
      const to = mod ? { row: 0, col: 0 } : { row: this.a.row, col: 0 };
      this.reveal(to);
      this.select(to);
    } else if (e.key === 'End') {
      e.preventDefault();
      const to = mod ? { row: Math.max(0, this.sheet.rows - 1), col: Math.max(0, this.sheet.cols - 1) } : { row: this.a.row, col: Math.max(0, this.sheet.cols - 1) };
      this.reveal(to);
      this.select(to);
    } else if (e.key === 'Enter' || e.key === 'F2') { e.preventDefault(); this.edit(); }
    else if (e.key === 'Delete' || e.key === 'Backspace') { e.preventDefault(); this.clear(); }
    else if (e.key.length === 1 && !mod && !e.altKey) { e.preventDefault(); this.edit(e.key); }
  }

  reveal({ row, col }) {
    const top = this.top(), seen = (this.el.clientHeight - ROW) / ROW;
    const perRow = this.rows * ROW <= MAX_HEIGHT ? ROW : (this.height + ROW - this.el.clientHeight) / (this.rows - seen);
    if (row < top) this.el.scrollTop = row * perRow;
    else if (row + 1 > top + seen) this.el.scrollTop = (row + 1 - seen) * perRow;
    const x = this.el.scrollLeft, w = this.el.clientWidth - HEAD_W;
    if (this.left[col] < x) this.el.scrollLeft = this.left[col];
    else if (this.left[col + 1] > x + w) this.el.scrollLeft = this.left[col + 1] - w;
  }

  clear() {
    if (!this.sheet.editable) return;
    const [r1, r2, c1, c2] = this.box(), edits = [];
    for (let r = r1; r <= Math.min(r2, this.sheet.rows - 1); r++) for (let c = c1; c <= Math.min(c2, this.sheet.cols - 1); c++) if (this.sheet.cell(r, c) && !this.sheet.covered(r, c)) edits.push({ cell: cellName(r, c), value: null });
    if (edits.length) this.onEdit(edits);
  }

  edit(typed) {
    if (!this.sheet.editable) return;
    this.stopEdit?.(true);
    const at = this.a, was = this.sheet.input(at.row, at.col);
    const input = h('input', { 'aria-label': `Value of ${cellName(at.row, at.col)}`, style: { left: `${this.left[at.col] + HEAD_W}px`, top: `${this.el.scrollTop + ROW + (at.row - this.top()) * ROW}px`, width: `${Math.max(120, this.left[at.col + 1] - this.left[at.col])}px`, height: `${ROW}px` } });
    input.value = typed ?? was;
    let done = false;
    this.stopEdit = (save) => {
      if (done) return;
      done = true;
      this.stopEdit = null;
      input.remove();
      if (save && input.value !== was) this.onEdit([{ cell: cellName(at.row, at.col), ...this.sheet.parse(input.value) }]);
    };
    input.addEventListener('blur', () => this.stopEdit?.(true));
    input.addEventListener('keydown', (e) => {
      if (e.isComposing) return;
      if (e.key === 'Escape') { this.stopEdit(false); this.el.focus(); }
      if (e.key === 'Enter' || e.key === 'Tab') {
        e.preventDefault();
        this.stopEdit(true);
        this.el.focus();
        const to = e.key === 'Enter' ? { row: at.row + 1, col: at.col } : { row: at.row, col: Math.min(this.cols - 1, at.col + 1) };
        this.reveal(to);
        this.select(to);
      }
    });
    this.el.append(input);
    input.focus();
    if (typed === undefined) input.select();
  }

  copy(e) {
    if (e.target.tagName === 'INPUT') return;
    const [r1, r2, c1, c2] = this.box(), lines = [];
    for (let r = r1; r <= Math.min(r2, this.sheet.rows); r++) lines.push(Array.from({ length: c2 - c1 + 1 }, (_, i) => this.sheet.cell(r, c1 + i)?.text ?? '').join('\t'));
    e.clipboardData.setData('text/plain', lines.join('\n'));
    e.preventDefault();
  }

  paste(e) {
    if (!this.sheet.editable || e.target.tagName === 'INPUT') return;
    const raw = e.clipboardData?.getData('text/plain');
    if (!raw) return;
    e.preventDefault();
    const rows = raw.replace(/\r\n/g, '\n').replace(/\n$/, '').split('\n').map((l) => l.split('\t'));
    const edits = [];
    for (let r = 0; r < rows.length; r++) {
      for (let c = 0; c < rows[r].length; c++) {
        const destRow = this.a.row + r, destCol = this.a.col + c;
        if (this.sheet.covered(destRow, destCol)) continue;
        edits.push({ cell: cellName(destRow, destCol), ...this.sheet.parse(rows[r][c]) });
      }
    }
    if (edits.length) this.onEdit(edits);
  }

  keep() { return { a: this.a, b: this.b, x: this.el.scrollLeft, y: this.el.scrollTop }; }
  close() { this.resized.disconnect(); }
}
