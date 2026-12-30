// Shared controls for zoom, keyboard shortcuts, and document search across Office viewers.
import { h } from './dom.js';

/** Formats a scale factor as a percentage label. */
export const pct = (s) => `${Math.round(s * 100)}%`;

/** Builds the standard − / Fit (%) / + zoom group. Returns { el, update(scale, isFit) }. */
export function zoomControl({ onOut, onFit, onIn }) {
  const fitBtn = h('button', { type: 'button', title: 'Fit to width (Ctrl+0)', 'aria-label': 'Fit to width', onclick: onFit }, 'Fit');
  const el = h('div', { class: 'group', role: 'group', 'aria-label': 'Zoom' },
    h('button', { type: 'button', 'aria-label': 'Zoom out', title: 'Zoom out (Ctrl+−)', onclick: onOut }, '−'),
    fitBtn,
    h('button', { type: 'button', 'aria-label': 'Zoom in', title: 'Zoom in (Ctrl++)', onclick: onIn }, '+'),
  );
  return {
    el,
    update(scale, isFit) {
      const label = isFit ? 'Fit' : pct(scale);
      fitBtn.textContent = label;
      fitBtn.setAttribute('aria-pressed', String(isFit));
      fitBtn.title = isFit ? `Fitted to width (${pct(scale)})` : 'Fit to width (Ctrl+0)';
    },
  };
}

/** Builds a find box with previous/next match controls and a match counter. */
export function findControl({ placeholder = 'Find', label = 'Find in document', onSearch, onStep }) {
  const input = h('input', {
    type: 'search',
    placeholder,
    'aria-label': label,
    onkeydown: (e) => {
      if (e.key === 'Enter') {
        e.preventDefault();
        if (onStep && e.shiftKey) void onStep(-1, input.value);
        else void onSearch(input.value, e.shiftKey ? -1 : 1);
      } else if (e.key === 'Escape' && input.value) {
        e.preventDefault();
        input.value = '';
        void onSearch('', 1);
      }
    },
    oninput: (e) => {
      if (!e.target.value) void onSearch('', 1);
    },
  });
  const count = h('span', { class: 'find-count', 'aria-live': 'polite', hidden: true });
  const prev = h('button', { type: 'button', class: 'icon-btn', 'aria-label': 'Previous match', title: 'Previous match (Shift+Enter)', hidden: true, onclick: () => void (onStep ? onStep(-1, input.value) : onSearch(input.value, -1)) }, '‹');
  const next = h('button', { type: 'button', class: 'icon-btn', 'aria-label': 'Next match', title: 'Next match (Enter)', hidden: true, onclick: () => void (onStep ? onStep(1, input.value) : onSearch(input.value, 1)) }, '›');
  const el = h('div', { class: 'find-box' }, input, count, prev, next);
  return {
    el,
    input,
    focus() { input.focus(); input.select(); },
    setStatus(index, total) {
      if (!total) {
        count.hidden = true;
        prev.hidden = true;
        next.hidden = true;
        count.textContent = '';
        return;
      }
      count.hidden = false;
      count.textContent = `${index + 1}/${total}`;
      prev.hidden = total < 2;
      next.hidden = total < 2;
    },
  };
}

/** Registers common viewer shortcuts (Ctrl/Cmd+F, Ctrl/Cmd++/-/0) and returns a cleanup function. */
export function bindShortcuts({ onFind, onZoomIn, onZoomOut, onZoomFit, onKey }) {
  const handler = (e) => {
    const mod = e.ctrlKey || e.metaKey;
    if (mod && !e.altKey) {
      const k = e.key.toLowerCase();
      if (k === 'f' && onFind) { e.preventDefault(); onFind(); return; }
      if ((k === '=' || k === '+') && onZoomIn) { e.preventDefault(); onZoomIn(); return; }
      if (k === '-' && onZoomOut) { e.preventDefault(); onZoomOut(); return; }
      if (k === '0' && onZoomFit) { e.preventDefault(); onZoomFit(); return; }
    }
    onKey?.(e);
  };
  window.addEventListener('keydown', handler);
  return () => window.removeEventListener('keydown', handler);
}

/** Enables two-finger pinch-to-zoom on touch screens. Returns a cleanup function. */
export function bindPinchZoom(el, getScale, setScale, min = 0.25, max = 5) {
  let startDist = 0, startScale = 1, active = false;
  const dist = (t) => Math.hypot(t[0].clientX - t[1].clientX, t[0].clientY - t[1].clientY);
  const onStart = (e) => {
    if (e.touches.length === 2) {
      startDist = dist(e.touches);
      startScale = getScale();
      active = startDist > 10;
    }
  };
  const onMove = (e) => {
    if (!active || e.touches.length !== 2) return;
    e.preventDefault();
    const ratio = dist(e.touches) / startDist;
    const next = Math.min(max, Math.max(min, startScale * ratio));
    setScale(next);
  };
  const onEnd = (e) => { if (e.touches.length < 2) active = false; };
  el.addEventListener('touchstart', onStart, { passive: true });
  el.addEventListener('touchmove', onMove, { passive: false });
  el.addEventListener('touchend', onEnd, { passive: true });
  el.addEventListener('touchcancel', onEnd, { passive: true });
  return () => {
    el.removeEventListener('touchstart', onStart);
    el.removeEventListener('touchmove', onMove);
    el.removeEventListener('touchend', onEnd);
    el.removeEventListener('touchcancel', onEnd);
  };
}

/** Copies text to clipboard using Clipboard API when available, with a textarea fallback. */
export async function copyText(text) {
  try {
    await navigator.clipboard.writeText(text);
    return true;
  } catch {
    const ta = h('textarea', { style: { position: 'fixed', left: '-9999px', top: '0' } });
    ta.value = text;
    document.body.append(ta);
    ta.select();
    let ok = false;
    try { ok = document.execCommand('copy'); } catch { ok = false; }
    ta.remove();
    return ok;
  }
}
