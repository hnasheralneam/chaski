import { renderAsync } from 'docx-preview';
import { bindPinchZoom, bindShortcuts, copyText, findControl, zoomControl } from './controls.js';
import { h, plural } from './dom.js';

/** Shows a Word document as pages with search, heading outline, word count, and quick copy. */
export async function showWord(root, bytes, ui, keep) {
  const scroll = h('div', { class: 'scroll word', tabindex: '0', 'aria-label': 'Document' });
  const outlineEl = h('div', { class: 'outline-panel', role: 'navigation', 'aria-label': 'Contents', hidden: true });
  const body = h('div');
  const styles = h('div');
  scroll.append(styles, body);
  root.replaceChildren(outlineEl, scroll);
  try {
    // Embedded web pages stay out, and pictures come as data addresses.
    await renderAsync(bytes, body, styles, { className: 'docx', inWrapper: true, breakPages: true, ignoreLastRenderedPageBreak: false, useBase64URL: true, renderAltChunks: false, renderComments: false, experimental: false });
  } catch {
    throw new Error('This document is damaged or protected and cannot be shown.');
  }
  for (const a of body.querySelectorAll('a[href]')) if (!/^(https?:|#)/i.test(a.getAttribute('href'))) a.removeAttribute('href');
  const pages = [...body.querySelectorAll('section.docx')];
  for (const p of pages) {
    // Hand-rolled .docx files can omit <w:pgSz> and <w:pgMar>; keep them readable on a Letter-sized sheet with margins.
    if (!p.style.width) p.style.width = '816px';
    if (!p.style.paddingLeft && !p.style.paddingRight) {
      p.style.paddingLeft = '64px';
      p.style.paddingRight = '64px';
    }
    if (!p.style.paddingTop && !p.style.paddingBottom) {
      p.style.paddingTop = '56px';
      p.style.paddingBottom = '56px';
    }
  }
  const plainText = (body.innerText || body.textContent || '').trim();
  const words = plainText ? plainText.split(/\s+/).filter(Boolean).length : 0;

  let zoom = keep?.zoom ?? 0;
  let showOutline = keep?.outline ?? false;
  const widest = Math.max(1, ...pages.map((p) => p.offsetWidth));
  const now = () => Number(body.style.zoom) || 1;
  const zoomUI = zoomControl({
    onOut: () => set(Math.max(0.25, now() / 1.2)),
    onFit: () => set(0),
    onIn: () => set(Math.min(4, now() * 1.2)),
  });
  const apply = () => {
    const z = zoom || Math.min(1.5, Math.max(0.25, (scroll.clientWidth - 36) / widest));
    body.style.zoom = z;
    zoomUI.update(z, !zoom);
  };
  const set = (z) => { zoom = z; apply(); };
  apply();
  const resized = new ResizeObserver(() => { if (!zoom) apply(); });
  resized.observe(scroll);
  scroll.scrollTop = keep?.top ?? 0;

  // Build heading outline from Word Heading styles or semantic headings.
  const headings = [...body.querySelectorAll('h1, h2, h3, [class*="heading1"], [class*="heading2"], [class*="heading3"], [class*="title"]')]
    .filter((el) => el.textContent.trim().length > 0 && el.textContent.trim().length < 180);
  const uniqueHeadings = [];
  for (const el of headings) {
    if (!uniqueHeadings.some((u) => u.contains(el) || el.contains(u))) uniqueHeadings.push(el);
  }
  const outlineBtn = uniqueHeadings.length > 0 && h('button', {
    type: 'button',
    class: 'side-toggle',
    title: 'Show document headings',
    'aria-pressed': String(showOutline),
    onclick: () => {
      showOutline = !showOutline;
      outlineEl.hidden = !showOutline;
      outlineBtn.setAttribute('aria-pressed', String(showOutline));
    },
  }, 'Contents');
  if (uniqueHeadings.length > 0) {
    for (const el of uniqueHeadings) {
      const cls = el.className || '';
      const depth = /h2|heading2/i.test(el.tagName + cls) ? 1 : /h3|heading3/i.test(el.tagName + cls) ? 2 : 0;
      outlineEl.append(h('button', {
        type: 'button',
        class: 'outline-item',
        style: { paddingLeft: `${12 + depth * 14}px` },
        title: el.textContent.trim(),
        onclick: () => el.scrollIntoView({ behavior: 'smooth', block: 'start' }),
      }, el.textContent.trim()));
    }
    outlineEl.hidden = !showOutline;
  }

  // Search with inline <mark> highlights that cleanly restore text nodes.
  let marks = [], matchAt = 0, lastQuery = '';
  const clearMarks = () => {
    for (const m of marks) {
      const parent = m.parentNode;
      if (!parent) continue;
      parent.replaceChild(document.createTextNode(m.textContent), m);
      parent.normalize();
    }
    marks = [];
  };
  const focusMark = () => {
    for (let i = 0; i < marks.length; i++) marks[i].classList.toggle('current', i === matchAt);
    marks[matchAt]?.scrollIntoView({ behavior: 'smooth', block: 'center' });
    findUI.setStatus(matchAt, marks.length);
  };
  const findUI = findControl({
    placeholder: 'Find',
    label: 'Find in document',
    onStep: (dir) => {
      if (!marks.length) return;
      matchAt = (matchAt + dir + marks.length) % marks.length;
      focusMark();
    },
    onSearch: (raw, dir = 1) => {
      const q = raw.trim().toLowerCase();
      if (!q) { lastQuery = ''; clearMarks(); findUI.setStatus(0, 0); ui.note(''); return; }
      if (q === lastQuery && marks.length) {
        matchAt = (matchAt + dir + marks.length) % marks.length;
        focusMark();
        return;
      }
      clearMarks();
      lastQuery = q;
      const walker = document.createTreeWalker(body, NodeFilter.SHOW_TEXT, {
        acceptNode: (n) => (n.nodeValue && n.nodeValue.toLowerCase().includes(q) && !['STYLE', 'SCRIPT'].includes(n.parentElement?.tagName) ? NodeFilter.FILTER_ACCEPT : NodeFilter.FILTER_SKIP),
      });
      const nodes = [];
      let n;
      while ((n = walker.nextNode())) nodes.push(n);
      for (const node of nodes) {
        const text = node.nodeValue, lower = text.toLowerCase();
        let pos = 0, idx;
        const frag = document.createDocumentFragment();
        while ((idx = lower.indexOf(q, pos)) >= 0) {
          if (idx > pos) frag.append(document.createTextNode(text.slice(pos, idx)));
          const mark = h('mark', { class: 'word-hit', text: text.slice(idx, idx + q.length) });
          marks.push(mark);
          frag.append(mark);
          pos = idx + q.length;
        }
        if (pos < text.length) frag.append(document.createTextNode(text.slice(pos)));
        node.parentNode?.replaceChild(frag, node);
      }
      if (!marks.length) {
        findUI.setStatus(0, 0);
        ui.note(`“${raw.trim()}” was not found.`);
        return;
      }
      ui.note('');
      matchAt = 0;
      focusMark();
    },
  });

  const stats = h('span', { id: 'info', title: `${plural(pages.length, 'page')}, ${plural(words, 'word')}` },
    `${plural(pages.length, 'page')} · ${plural(words, 'word')}`,
  );
  const copyBtn = h('button', {
    type: 'button',
    title: 'Copy all text from this document',
    onclick: async () => {
      const ok = await copyText(plainText);
      ui.note(ok ? 'Copied text to clipboard.' : 'Could not copy text.');
      if (ok) setTimeout(() => ui.note(''), 1800);
    },
  }, 'Copy text');

  const unbind = bindShortcuts({
    onFind: () => findUI.focus(),
    onZoomIn: () => set(Math.min(4, now() * 1.2)),
    onZoomOut: () => set(Math.max(0.25, now() / 1.2)),
    onZoomFit: () => set(0),
  });

  const unbindPinch = bindPinchZoom(scroll, now, (z) => set(z), 0.25, 4);
  ui.tools(
    outlineBtn || null,
    stats,
    zoomUI.el,
    findUI.el,
    copyBtn,
  );
  return {
    place: () => ({ where: '', quote: String(getSelection()).trim() }),
    keep: () => ({ top: scroll.scrollTop, zoom, outline: showOutline }),
    close: () => { unbind(); unbindPinch(); clearMarks(); resized.disconnect(); },
  };
}
