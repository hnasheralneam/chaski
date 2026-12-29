import * as worker from 'pdfjs-dist/build/pdf.worker.mjs';
import { GlobalWorkerOptions, TextLayer, getDocument, setLayerDimensions } from 'pdfjs-dist/build/pdf.mjs';
import { h } from './dom.js';

// The page may not start workers, so pdf.js runs in the page itself, which it does when it finds this.
globalThis.pdfjsWorker = worker;
GlobalWorkerOptions.workerSrc = 'inline';

const MAX_PIXELS = 16e6;

/** Shows a PDF. Pages are drawn when they come near the window, and let go when they are far away. */
export async function showPdf(root, bytes, ui, keep) {
  const task = getDocument({ data: bytes.slice(), isEvalSupported: false, enableXfa: false, stopAtErrors: false });
  let doc;
  try {
    doc = await task.promise;
  } catch (e) {
    throw new Error(e.name === 'PasswordException' ? 'This PDF is protected with a password.' : 'This PDF is damaged and cannot be shown.');
  }
  const first = (await doc.getPage(1)).getViewport({ scale: 1 });
  const scroll = h('div', { class: 'scroll pages', tabindex: '0', 'aria-label': 'Pages' });
  const thumbs = h('div', { class: 'thumbs', role: 'navigation', 'aria-label': 'Page list' });
  root.replaceChildren(doc.numPages > 1 ? thumbs : '', scroll);
  let zoom = keep?.zoom ?? 0; // 0 fits the width
  let current = 1, query = '', closed = false;
  const fit = () => Math.max(0.2, (scroll.clientWidth - 26) / first.width);
  const scale = () => zoom || fit();

  const pages = Array.from({ length: doc.numPages }, (_, i) => ({ n: i + 1, size: first, el: h('div', { class: 'page', 'data-page': i + 1 }), state: '' }));
  scroll.append(...pages.map((p) => p.el));
  const layout = () => { for (const p of pages) { p.el.style.width = `${p.size.width * scale()}px`; p.el.style.height = `${p.size.height * scale()}px`; p.el.style.setProperty('--scale-factor', scale()); } };

  async function draw(p) {
    const wanted = `${scale()} ${query}`;
    if (p.state === wanted || closed) return;
    p.state = wanted;
    const page = await doc.getPage(p.n);
    const base = page.getViewport({ scale: 1 });
    if (base.width !== p.size.width || base.height !== p.size.height) { p.size = base; layout(); }
    const viewport = page.getViewport({ scale: scale() });
    const ratio = Math.min(devicePixelRatio || 1, Math.sqrt(MAX_PIXELS / (viewport.width * viewport.height)));
    const canvas = h('canvas', { width: Math.floor(viewport.width * ratio), height: Math.floor(viewport.height * ratio), role: 'img', 'aria-label': `Page ${p.n}` });
    const layer = h('div', { class: 'textLayer' });
    p.render?.cancel();
    p.render = page.render({ canvas, viewport, transform: ratio === 1 ? undefined : [ratio, 0, 0, ratio, 0, 0] });
    try { await p.render.promise; } catch { if (p.state === wanted) p.state = ''; return; }
    if (closed || p.state !== wanted) return;
    p.el.replaceChildren(canvas, layer);
    setLayerDimensions(layer, viewport);
    const text = new TextLayer({ textContentSource: page.streamTextContent(), container: layer, viewport });
    await text.render();
    if (query) for (const d of text.textDivs) if (d.textContent.toLowerCase().includes(query)) d.classList.add('hit');
  }
  const near = new IntersectionObserver((entries) => {
    for (const e of entries) {
      const p = pages[Number(e.target.dataset.page) - 1];
      p.near = e.isIntersecting;
      if (p.near) void draw(p);
      else { p.render?.cancel(); p.state = ''; p.el.replaceChildren(); }
    }
  }, { root: scroll, rootMargin: '100% 0px' });

  const redraw = () => { layout(); for (const p of pages) if (p.near) void draw(p); };
  const go = (n, behavior) => { current = Math.min(Math.max(n, 1), pages.length); scroll.scrollTo({ top: pages[current - 1].el.offsetTop - 8, behavior }); count(); };
  const info = h('span', { id: 'info' });
  const count = () => {
    info.textContent = `Page ${current} of ${pages.length}`;
    thumbs.querySelector('[aria-current]')?.removeAttribute('aria-current');
    thumbs.children[current - 1]?.setAttribute('aria-current', 'page');
  };
  scroll.addEventListener('scroll', () => {
    const y = scroll.scrollTop + scroll.clientHeight / 3;
    let n = 1;
    for (const p of pages) { if (p.el.offsetTop <= y) n = p.n; else break; }
    if (n !== current) { current = n; count(); }
  });

  const small = new IntersectionObserver((entries) => {
    for (const e of entries.filter((x) => x.isIntersecting)) {
      small.unobserve(e.target);
      void doc.getPage(Number(e.target.dataset.page)).then((page) => {
        const v = page.getViewport({ scale: 1 });
        const viewport = page.getViewport({ scale: 200 / v.width });
        const canvas = h('canvas', { width: viewport.width, height: viewport.height, 'aria-hidden': 'true' });
        return page.render({ canvas, viewport }).promise.then(() => e.target.prepend(canvas));
      }).catch(() => {});
    }
  }, { root: thumbs, rootMargin: '200px' });
  if (doc.numPages > 1) for (const p of pages) { const b = h('button', { type: 'button', 'data-page': p.n, 'aria-label': `Go to page ${p.n}`, onclick: () => go(p.n) }, String(p.n)); thumbs.append(b); small.observe(b); }

  const texts = [];
  async function search(value) {
    const next = value.trim().toLowerCase();
    if (!next) { query = ''; redraw(); ui.note(''); return; }
    const from = next === query ? current : current - 1; // Enter again goes to the next page with a match
    query = next;
    for (let i = 0; i < pages.length; i++) {
      const at = (from + i) % pages.length;
      texts[at] ??= (await (await doc.getPage(at + 1)).getTextContent()).items.map((t) => t.str ?? '').join(' ').toLowerCase();
      if (closed || query !== next) return;
      if (texts[at].includes(next)) { ui.note(''); redraw(); go(at + 1); return; }
    }
    redraw();
    ui.note(`“${value.trim()}” was not found.`);
  }
  const setZoom = (z) => { const at = current; zoom = z; redraw(); go(at); };
  ui.tools(
    info,
    h('div', { class: 'group', role: 'group', 'aria-label': 'Zoom' },
      h('button', { type: 'button', 'aria-label': 'Zoom out', onclick: () => setZoom(Math.max(0.25, scale() / 1.2)) }, '−'),
      h('button', { type: 'button', onclick: () => setZoom(0) }, 'Fit'),
      h('button', { type: 'button', 'aria-label': 'Zoom in', onclick: () => setZoom(Math.min(5, scale() * 1.2)) }, '+'),
    ),
    h('input', { type: 'search', placeholder: 'Find', 'aria-label': 'Find in document', onkeydown: (e) => { if (e.key === 'Enter') void search(e.target.value); }, oninput: (e) => { if (!e.target.value) void search(''); } }),
  );
  layout();
  for (const p of pages) near.observe(p.el);
  if (keep) { current = Math.min(keep.page, pages.length); scroll.scrollTop = keep.top; }
  count();
  const resized = new ResizeObserver(() => { if (!zoom) redraw(); });
  resized.observe(scroll);
  return {
    place: () => {
      const picked = String(getSelection()).trim();
      return { where: `page ${current}`, quote: picked };
    },
    keep: () => ({ page: current, top: scroll.scrollTop, zoom }),
    close: () => { closed = true; near.disconnect(); small.disconnect(); resized.disconnect(); void task.destroy(); },
  };
}
