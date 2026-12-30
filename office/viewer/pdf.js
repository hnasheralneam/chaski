import * as worker from 'pdfjs-dist/build/pdf.worker.mjs';
import { GlobalWorkerOptions, TextLayer, getDocument, setLayerDimensions } from 'pdfjs-dist/build/pdf.mjs';
import { bindPinchZoom, bindShortcuts, findControl, zoomControl } from './controls.js';
import { h } from './dom.js';

// The page may not start workers, so pdf.js runs in the page itself, which it does when it finds this.
globalThis.pdfjsWorker = worker;
GlobalWorkerOptions.workerSrc = 'inline';

const MAX_PIXELS = 6e6;

function releaseCanvases(el) {
  for (const c of el.querySelectorAll('canvas')) {
    c.width = 0;
    c.height = 0;
  }
}

/** Shows a PDF. Pages are drawn when they come near the window, and let go when they are far away. */
export async function showPdf(root, bytes, ui, keep) {
  const task = getDocument({ data: bytes.slice(), isEvalSupported: false, enableXfa: false, stopAtErrors: false });
  let doc;
  try {
    doc = await task.promise;
  } catch (e) {
    throw new Error(e.name === 'PasswordException' ? 'This PDF is protected with a password.' : 'This PDF is damaged and cannot be shown.');
  }
  const unit = ui.unit ?? 'page', Unit = unit[0].toUpperCase() + unit.slice(1);
  const first = (await doc.getPage(1)).getViewport({ scale: 1 });
  const scroll = h('div', { class: 'scroll pages', tabindex: '0', 'aria-label': `${Unit}s` });
  const thumbs = h('div', { class: 'thumbs', role: 'navigation', 'aria-label': `${Unit} list` });
  const outlineEl = h('div', { class: 'outline-panel', role: 'navigation', 'aria-label': 'Contents', hidden: true });
  const formEl = h('div', { class: 'form-panel', role: 'form', 'aria-label': 'Fill form', hidden: true });
  let showSide = keep?.side ?? (doc.numPages > 1 ? 'thumbs' : '');
  let hasOutline = false, hasForm = false;
  root.replaceChildren(doc.numPages > 1 ? thumbs : '', outlineEl, scroll, formEl);

  let zoom = keep?.zoom ?? 0; // 0 fits the width
  let current = 1, query = '', closed = false;
  const fit = () => Math.max(0.2, (scroll.clientWidth - 26) / first.width);
  const scale = () => zoom || fit();

  const pages = Array.from({ length: doc.numPages }, (_, i) => ({
    n: i + 1,
    size: first,
    el: h('div', { class: 'page', 'data-page': i + 1, onpointerdown: () => { current = i + 1; count(); } }),
    state: '',
  }));
  scroll.append(...pages.map((p) => p.el));
  const layout = () => {
    const s = scale();
    for (const p of pages) {
      p.el.style.width = `${p.size.width * s}px`;
      p.el.style.height = `${p.size.height * s}px`;
      p.el.style.setProperty('--scale-factor', s);
    }
    zoomUI.update(s, !zoom);
  };

  async function draw(p) {
    const wanted = `${scale()} ${query}`;
    if (p.state === wanted || closed) return;
    p.state = wanted;
    const page = await doc.getPage(p.n);
    const base = page.getViewport({ scale: 1 });
    if (base.width !== p.size.width || base.height !== p.size.height) { p.size = base; layout(); }
    const viewport = page.getViewport({ scale: scale() });
    const ratio = Math.min(devicePixelRatio || 1, 2, Math.sqrt(MAX_PIXELS / (viewport.width * viewport.height)));
    const canvas = h('canvas', { width: Math.floor(viewport.width * ratio), height: Math.floor(viewport.height * ratio), role: 'img', 'aria-label': `${Unit} ${p.n}` });
    const layer = h('div', { class: 'textLayer' });
    p.render?.cancel();
    p.render = page.render({ canvas, viewport, transform: ratio === 1 ? undefined : [ratio, 0, 0, ratio, 0, 0] });
    try { await p.render.promise; } catch { canvas.width = 0; canvas.height = 0; if (p.state === wanted) p.state = ''; return; }
    if (closed || p.state !== wanted) { canvas.width = 0; canvas.height = 0; return; }
    releaseCanvases(p.el);
    p.el.replaceChildren(canvas, layer);
    setLayerDimensions(layer, viewport);
    const text = new TextLayer({ textContentSource: page.streamTextContent(), container: layer, viewport });
    try { await text.render(); } catch { return; }
    if (closed || p.state !== wanted) return;
    if (query) {
      for (const d of text.textDivs) {
        if (d.textContent.toLowerCase().includes(query)) d.classList.add('hit');
      }
    }
  }

  const near = new IntersectionObserver((entries) => {
    for (const e of entries) {
      const p = pages[Number(e.target.dataset.page) - 1];
      p.near = e.isIntersecting;
      if (p.near) void draw(p);
      else { p.render?.cancel(); p.state = ''; releaseCanvases(p.el); p.el.replaceChildren(); }
    }
  }, { root: scroll, rootMargin: '100% 0px' });

  const redraw = () => { layout(); for (const p of pages) if (p.near) void draw(p); };
  const go = (n, behavior) => {
    current = Math.min(Math.max(Number(n) || 1, 1), pages.length);
    scroll.scrollTo({ top: pages[current - 1].el.offsetTop - 8, behavior });
    count();
  };

  const info = h('span', { id: 'info' });
  const prevBtn = h('button', { type: 'button', class: 'icon-btn', 'aria-label': `Previous ${unit}`, title: `Previous ${unit}`, onclick: () => go(current - 1) }, '‹');
  const nextBtn = h('button', { type: 'button', class: 'icon-btn', 'aria-label': `Next ${unit}`, title: `Next ${unit}`, onclick: () => go(current + 1) }, '›');
  const jump = () => {
    const input = h('input', {
      type: 'number',
      min: '1',
      max: String(pages.length),
      value: String(current),
      class: 'page-jump',
      'aria-label': `Go to ${unit} number`,
      onkeydown: (e) => {
        if (e.key === 'Enter') { go(Number(input.value)); info.replaceChildren(pageLabel()); }
        else if (e.key === 'Escape') { info.replaceChildren(pageLabel()); }
      },
      onblur: () => info.replaceChildren(pageLabel()),
    });
    info.replaceChildren(input);
    input.focus();
    input.select();
  };
  const pageLabel = () => {
    const btn = h('button', { type: 'button', class: 'page-label', title: `Click to jump to a ${unit}`, onclick: pages.length > 1 ? jump : undefined }, `${Unit} ${current} of ${pages.length}`);
    return btn;
  };
  const syncSide = () => {
    thumbs.hidden = showSide !== 'thumbs' || doc.numPages <= 1;
    outlineEl.hidden = showSide !== 'outline' || !hasOutline;
    formEl.hidden = showSide !== 'form' || !hasForm;
    thumbsBtn?.setAttribute('aria-pressed', String(showSide === 'thumbs'));
    outlineBtn?.setAttribute('aria-pressed', String(showSide === 'outline'));
    formBtn?.setAttribute('aria-pressed', String(showSide === 'form'));
  };
  const count = () => {
    if (!info.querySelector('input')) info.replaceChildren(pageLabel());
    prevBtn.disabled = current <= 1;
    nextBtn.disabled = current >= pages.length;
    thumbs.querySelector('[aria-current]')?.removeAttribute('aria-current');
    const active = thumbs.children[current - 1];
    if (active) {
      active.setAttribute('aria-current', 'page');
      if (active.offsetTop < thumbs.scrollTop || active.offsetTop + active.offsetHeight > thumbs.scrollTop + thumbs.clientHeight) {
        thumbs.scrollTop = active.offsetTop - 8;
      }
    }
    ui.onPage?.(current);
  };
  scroll.addEventListener('scroll', () => {
    const y = scroll.scrollTop + scroll.clientHeight / 3;
    let n = 1;
    for (const p of pages) { if (p.el.offsetTop <= y) n = p.n; else break; }
    // The last pages may never come to the top, so one that was chosen stays.
    if (n < current && scroll.scrollTop + scroll.clientHeight >= scroll.scrollHeight - 2) return;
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
  if (doc.numPages > 1) {
    for (const p of pages) {
      const b = h('button', { type: 'button', 'data-page': p.n, 'aria-label': `Go to ${unit} ${p.n}`, onclick: () => go(p.n) }, String(p.n));
      thumbs.append(b);
      small.observe(b);
    }
  }

  // Search across all pages and track matching page numbers.
  const texts = [];
  let matches = [], matchAt = 0;
  const findUI = findControl({
    placeholder: 'Find',
    label: 'Find in document',
    onSearch: (v, dir) => search(v, dir),
    onStep: (dir) => stepMatch(dir),
  });
  function stepMatch(dir) {
    if (!matches.length) return;
    matchAt = (matchAt + dir + matches.length) % matches.length;
    findUI.setStatus(matchAt, matches.length);
    go(matches[matchAt]);
  }
  async function search(value, dir = 1) {
    const next = value.trim().toLowerCase();
    if (!next) {
      query = '';
      matches = [];
      matchAt = 0;
      findUI.setStatus(0, 0);
      redraw();
      ui.note('');
      return;
    }
    if (next === query && matches.length) {
      stepMatch(dir);
      return;
    }
    query = next;
    matches = [];
    for (let i = 0; i < pages.length; i++) {
      texts[i] ??= (await (await doc.getPage(i + 1)).getTextContent()).items.map((t) => t.str ?? '').join(' ').toLowerCase();
      if (closed || query !== next) return;
      if (texts[i].includes(next)) matches.push(i + 1);
    }
    if (!matches.length) {
      findUI.setStatus(0, 0);
      redraw();
      ui.note(`“${value.trim()}” was not found.`);
      return;
    }
    ui.note('');
    const firstNear = matches.findIndex((p) => p >= current);
    matchAt = firstNear >= 0 ? firstNear : 0;
    findUI.setStatus(matchAt, matches.length);
    redraw();
    go(matches[matchAt]);
  }

  const setZoom = (z) => { const at = current; zoom = z; redraw(); go(at); };
  const zoomUI = zoomControl({
    onOut: () => setZoom(Math.max(0.25, scale() / 1.2)),
    onFit: () => setZoom(0),
    onIn: () => setZoom(Math.min(5, scale() * 1.2)),
  });
  const thumbsBtn = doc.numPages > 1 && h('button', {
    type: 'button',
    class: 'side-toggle',
    title: `Show ${unit} thumbnails`,
    onclick: () => { showSide = showSide === 'thumbs' ? '' : 'thumbs'; syncSide(); },
  }, `${Unit}s`);
  const outlineBtn = h('button', {
    type: 'button',
    class: 'side-toggle',
    hidden: true,
    title: 'Show table of contents',
    onclick: () => { showSide = showSide === 'outline' ? '' : 'outline'; syncSide(); },
  }, 'Contents');
  const formBtn = h('button', {
    type: 'button',
    hidden: true,
    title: 'Fill in PDF form fields',
    onclick: () => { showSide = showSide === 'form' ? '' : 'form'; syncSide(); },
  }, 'Fill form');
  const rotateBtn = ui.type === 'pdf' && h('button', {
    type: 'button',
    title: `Rotate ${unit} ${current} clockwise 90°`,
    'aria-label': 'Rotate page 90 degrees',
    onclick: async () => {
      ui.note('Rotating…');
      try {
        await ui.save('office_rotate', { pages: String(current), degrees: 90 });
        ui.note('');
      } catch (e) {
        ui.note(e.message, true);
      }
    },
  }, 'Rotate');

  const navGroup = doc.numPages > 1
    ? h('div', { class: 'pill-cluster pager', role: 'group', 'aria-label': `${Unit} navigation` }, prevBtn, info, nextBtn)
    : info;
  const sideGroup = [thumbsBtn, outlineBtn].filter(Boolean);
  ui.tools(
    sideGroup.length ? h('div', { class: 'pill-cluster view-toggles', role: 'group', 'aria-label': 'Panels' }, ...sideGroup) : null,
    navGroup,
    zoomUI.el,
    findUI.el,
    rotateBtn || null,
    formBtn,
  );
  syncSide();
  layout();
  for (const p of pages) near.observe(p.el);
  if (keep) { current = Math.min(keep.page, pages.length); scroll.scrollTop = keep.top; }
  count();

  // Detect fillable AcroForm fields on real PDFs.
  if (ui.type === 'pdf' && ui.save) {
    void ui.save('office_form_fields', {}).then((res) => {
      const fields = res?.fields ?? (typeof res === 'string' ? JSON.parse(res).fields : []);
      if (closed || !Array.isArray(fields) || !fields.length) return;
      const inputs = new Map();
      const saveForm = async () => {
        const values = {};
        for (const [name, getter] of inputs) values[name] = getter();
        ui.note('Saving form…');
        try {
          await ui.save('office_fill_form', { fields: values });
          ui.note('Form saved.');
          setTimeout(() => ui.note(''), 1800);
        } catch (e) {
          ui.note(e.message, true);
        }
      };
      formEl.append(h('div', { class: 'panel-head' }, h('strong', { text: 'Form fields' }), h('button', { type: 'button', class: 'primary', onclick: saveForm }, 'Save')));
      for (const f of fields) {
        let control, getter;
        if (f.type === 'checkbox') {
          control = h('input', { type: 'checkbox', checked: Boolean(f.value), 'aria-label': f.name });
          getter = () => control.checked;
          formEl.append(h('label', { class: 'form-check' }, control, h('span', { text: f.name })));
          inputs.set(f.name, getter);
          continue;
        }
        if ((f.type === 'dropdown' || f.type === 'radio' || f.type === 'list') && f.options?.length) {
          control = h('select', { 'aria-label': f.name },
            h('option', { value: '' }, 'Choose…'),
            ...f.options.map((opt) => h('option', { value: opt, selected: String(f.value) === String(opt) }, opt)),
          );
          getter = () => control.value;
        } else {
          control = h('input', { type: 'text', value: String(f.value ?? ''), 'aria-label': f.name });
          getter = () => control.value;
        }
        formEl.append(h('label', { class: 'form-field' }, h('span', { text: f.name }), control));
        inputs.set(f.name, getter);
      }
      hasForm = true;
      formBtn.hidden = false;
      syncSide();
    }).catch(() => {});
  }

  // Load PDF outline/bookmarks if present.
  void doc.getOutline().then(async (items) => {
    if (closed || !items?.length) return;
    const renderItems = (list, depth = 0) => {
      for (const item of list) {
        const btn = h('button', {
          type: 'button',
          class: 'outline-item',
          style: { paddingLeft: `${12 + Math.min(depth, 4) * 14}px` },
          title: item.title,
          onclick: async () => {
            try {
              const dest = typeof item.dest === 'string' ? await doc.getDestination(item.dest) : item.dest;
              if (dest?.[0]) {
                const idx = await doc.getPageIndex(dest[0]);
                go(idx + 1);
              }
            } catch { /* ignore broken bookmark */ }
          },
        }, item.title || 'Untitled');
        outlineEl.append(btn);
        if (item.items?.length) renderItems(item.items, depth + 1);
      }
    };
    renderItems(items);
    if (outlineEl.children.length) {
      hasOutline = true;
      outlineBtn.hidden = false;
      syncSide();
    }
  }).catch(() => {});

  const unbind = bindShortcuts({
    onFind: () => findUI.focus(),
    onZoomIn: () => setZoom(Math.min(5, scale() * 1.2)),
    onZoomOut: () => setZoom(Math.max(0.25, scale() / 1.2)),
    onZoomFit: () => setZoom(0),
    onKey: (e) => {
      if (['INPUT', 'TEXTAREA'].includes(e.target.tagName)) return;
      if (e.key === 'Home') { e.preventDefault(); go(1); }
      else if (e.key === 'End') { e.preventDefault(); go(pages.length); }
    },
  });
  const unbindPinch = bindPinchZoom(scroll, scale, (z) => setZoom(z), 0.25, 5);
  const resized = new ResizeObserver(() => { if (!zoom) redraw(); });
  resized.observe(scroll);
  return {
    place: () => {
      const picked = String(getSelection()).trim();
      return { where: `${unit} ${current}`, quote: picked };
    },
    keep: () => ({ page: current, top: scroll.scrollTop, zoom, side: showSide }),
    close: () => {
      closed = true;
      unbind();
      unbindPinch();
      near.disconnect();
      small.disconnect();
      resized.disconnect();
      for (const p of pages) {
        p.render?.cancel();
        releaseCanvases(p.el);
      }
      releaseCanvases(thumbs);
      try { void doc.cleanup(); } catch { /* ignore */ }
      void task.destroy();
    },
  };
}
