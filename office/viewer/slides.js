import { notesOf, openDeck, slidePaths } from '../cli/deck.mjs';
import { bindPinchZoom, bindShortcuts, findControl, zoomControl } from './controls.js';
import { openSlides } from './draw.js';
import { h } from './dom.js';
import { showPdf } from './pdf.js';

/** Shows a presentation: as the pages that the server drew, or else drawn here, with the notes for the speaker below. */
export async function showSlides(root, bytes, ui, keep, pdf) {
  let zip;
  try {
    zip = openDeck(bytes);
  } catch {
    if (!pdf) throw new Error('This presentation is damaged or protected and cannot be shown.');
  }
  // The server leaves out hidden slides, so its pages are numbered without them.
  const slides = (zip ? slidePaths(zip) : []).map((path, i) => ({ path, number: i + 1 })).filter(({ path }) => !pdf || zip.xml(path).documentElement.getAttribute('show') !== '0');
  const numberOf = (n) => slides[n - 1]?.number ?? n;
  const said = slides.map(({ path }) => { try { return notesOf(zip, path); } catch { return ''; } });
  const pages = h('div', { class: 'slides' }), words = h('div', { class: 'notes', role: 'note', 'aria-label': 'Speaker notes', tabindex: '0' });
  let open = keep?.notes ?? true;
  let present = keep?.present ?? false;
  const col = h('div', { class: present ? 'column presenting' : 'column' }, pages, words);
  const toggle = said.some(Boolean) && h('button', { type: 'button', title: 'Show what the speaker says', onclick: () => { open = !open; onPage(view?.keep().page ?? 1); } }, 'Notes');
  const setPresenting = (on) => {
    present = on;
    col.classList.toggle('presenting', present);
    presentBtn.setAttribute('aria-pressed', String(present));
    presentBtn.textContent = present ? 'Exit' : 'Present';
    presentBtn.title = present ? 'Exit fullscreen presentation (Esc)' : 'Present fullscreen';
  };
  const onFsChange = () => {
    if (!document.fullscreenElement && present) setPresenting(false);
  };
  document.addEventListener('fullscreenchange', onFsChange);
  const presentBtn = h('button', {
    type: 'button',
    title: present ? 'Exit fullscreen presentation (Esc)' : 'Present fullscreen',
    'aria-pressed': String(present),
    onclick: () => {
      const next = !present;
      setPresenting(next);
      if (next) {
        if (!document.fullscreenElement && document.documentElement.requestFullscreen) {
          document.documentElement.requestFullscreen().catch(() => {});
        }
      } else if (document.fullscreenElement && document.exitFullscreen) {
        document.exitFullscreen().catch(() => {});
      }
    },
  }, present ? 'Exit' : 'Present');
  const onPage = (n) => {
    words.textContent = said[n - 1] || 'No notes on this slide.';
    words.hidden = !toggle || !open;
    if (toggle) toggle.setAttribute('aria-pressed', String(open));
  };
  root.replaceChildren(col);
  const inner = {
    ...ui,
    unit: 'slide',
    onPage,
    tools: (first, ...rest) => {
      let panelGroup = first;
      if (toggle) {
        if (first?.classList?.contains('view-toggles')) {
          first.append(toggle);
        } else if (first) {
          panelGroup = h('div', { class: 'pill-cluster view-toggles', role: 'group', 'aria-label': 'Panels' }, first, toggle);
        } else {
          panelGroup = toggle;
        }
      }
      ui.tools(panelGroup, ...rest, presentBtn);
    },
  };
  let view;
  onPage(keep?.page ?? 1);
  view = await (pdf ? showPdf(pages, pdf, inner, keep) : drawn(pages, zip, inner, keep, said));
  const origClose = view.close;
  return {
    ...view,
    place: () => { const p = view.place(); return { ...p, where: `slide ${numberOf(view.keep().page)}` }; },
    keep: () => ({ ...view.keep(), notes: open, present }),
    close: () => { document.removeEventListener('fullscreenchange', onFsChange); origClose(); },
  };
}

/** The slides drawn in the page itself. Those near the window are drawn, and the others let go. */
async function drawn(root, zip, ui, keep, notes = []) {
  const deck = openSlides(zip), count = deck.paths.length;
  if (!count) throw new Error('This presentation has no slides.');
  const scroll = h('div', { class: 'scroll pages', tabindex: '0', 'aria-label': 'Slides' });
  const thumbs = h('div', { class: 'thumbs', role: 'navigation', 'aria-label': 'Slide list' });
  let showThumbs = keep?.showThumbs ?? (count > 1);
  thumbs.hidden = !showThumbs || count <= 1;
  root.replaceChildren(count > 1 ? thumbs : '', scroll);
  let zoom = keep?.zoom ?? 0, current = Math.min(keep?.page ?? 1, count);
  const fit = () => Math.max(0.1, (scroll.clientWidth - 26) / deck.size.w), scale = () => zoom || fit();
  const paint = (i, by) => {
    let el;
    try { el = deck.draw(i); } catch (e) { console.warn(e); deck.missing.add(`slide ${i + 1}`); el = h('div', { class: 'slide absent', style: { width: `${deck.size.w}px`, height: `${deck.size.h}px` } }, 'This slide cannot be shown'); }
    el.style.transform = `scale(${by})`;
    return el;
  };
  const pages = deck.paths.map((_, i) => h('div', { class: 'page', 'data-page': i + 1, role: 'group', 'aria-label': `Slide ${i + 1}`, onpointerdown: () => { current = i + 1; count1(); } }));
  scroll.append(...pages);
  const layout = () => {
    const s = scale();
    for (const p of pages) {
      p.style.width = `${deck.size.w * s}px`;
      p.style.height = `${deck.size.h * s}px`;
      if (p.firstChild) p.firstChild.style.transform = `scale(${s})`;
    }
    zoomUI.update(s, !zoom);
  };
  const tell = () => { if (deck.missing.size) ui.note(`Not shown here: ${[...deck.missing].join(', ')}. With LibreOffice on the server, slides show in full.`); };
  const near = new IntersectionObserver((entries) => {
    for (const e of entries) {
      if (!e.isIntersecting) e.target.replaceChildren();
      else if (!e.target.firstChild) e.target.append(paint(Number(e.target.dataset.page) - 1, scale()));
    }
    tell();
  }, { root: scroll, rootMargin: '100% 0px' });

  const info = h('span', { id: 'info' });
  const prevBtn = h('button', { type: 'button', class: 'icon-btn', 'aria-label': 'Previous slide', title: 'Previous slide (←)', onclick: () => go(current - 1) }, '‹');
  const nextBtn = h('button', { type: 'button', class: 'icon-btn', 'aria-label': 'Next slide', title: 'Next slide (→)', onclick: () => go(current + 1) }, '›');
  const jump = () => {
    const input = h('input', {
      type: 'number',
      min: '1',
      max: String(count),
      value: String(current),
      class: 'page-jump',
      'aria-label': 'Go to slide number',
      onkeydown: (e) => {
        if (e.key === 'Enter') { go(Number(input.value)); info.replaceChildren(slideLabel()); }
        else if (e.key === 'Escape') { info.replaceChildren(slideLabel()); }
      },
      onblur: () => info.replaceChildren(slideLabel()),
    });
    info.replaceChildren(input);
    input.focus();
    input.select();
  };
  const slideLabel = () => h('button', { type: 'button', class: 'page-label', title: 'Click to jump to a slide', onclick: count > 1 ? jump : undefined }, `Slide ${current} of ${count}`);

  const count1 = () => {
    if (!info.querySelector('input')) info.replaceChildren(slideLabel());
    prevBtn.disabled = current <= 1;
    nextBtn.disabled = current >= count;
    thumbs.querySelector('[aria-current]')?.removeAttribute('aria-current');
    const now = thumbs.children[current - 1];
    now?.setAttribute('aria-current', 'page');
    if (now && (now.offsetTop < thumbs.scrollTop || now.offsetTop + now.offsetHeight > thumbs.scrollTop + thumbs.clientHeight)) thumbs.scrollTop = now.offsetTop - 8;
    ui.onPage(current);
  };
  const go = (n) => { current = Math.min(Math.max(Number(n) || 1, 1), count); scroll.scrollTo({ top: pages[current - 1].offsetTop - 8 }); count1(); };
  scroll.addEventListener('scroll', () => {
    const y = scroll.scrollTop + scroll.clientHeight / 3;
    let n = 1;
    for (const p of pages) { if (p.offsetTop <= y) n = Number(p.dataset.page); else break; }
    // The last slides may never come to the top, so one that was chosen stays.
    if (n < current && scroll.scrollTop + scroll.clientHeight >= scroll.scrollHeight - 2) return;
    if (n !== current) { current = n; count1(); }
  });
  const small = new IntersectionObserver((entries) => {
    for (const e of entries.filter((x) => x.isIntersecting)) {
      small.unobserve(e.target);
      const view = e.target.firstChild, slide = paint(Number(e.target.dataset.page) - 1, view.clientWidth / deck.size.w);
      slide.setAttribute('inert', '');
      view.append(slide);
    }
  }, { root: thumbs, rootMargin: '200px' });
  if (count > 1) deck.paths.forEach((_, i) => {
    const b = h('button', { type: 'button', 'data-page': i + 1, 'aria-label': `Go to slide ${i + 1}`, onclick: () => go(i + 1) }, h('div', { class: 'small', 'aria-hidden': 'true', style: { aspectRatio: `${deck.size.w} / ${deck.size.h}` } }), String(i + 1));
    thumbs.append(b);
    small.observe(b);
  });
  const setZoom = (z) => { const at = current; zoom = z; layout(); go(at); };
  const zoomUI = zoomControl({
    onOut: () => setZoom(Math.max(0.15, scale() / 1.2)),
    onFit: () => setZoom(0),
    onIn: () => setZoom(Math.min(5, scale() * 1.2)),
  });
  const thumbsBtn = count > 1 && h('button', {
    type: 'button',
    class: 'side-toggle',
    title: 'Show slide thumbnails',
    'aria-pressed': String(showThumbs),
    onclick: () => {
      showThumbs = !showThumbs;
      thumbs.hidden = !showThumbs;
      thumbsBtn.setAttribute('aria-pressed', String(showThumbs));
    },
  }, 'Slides');

  // Search across slide text and speaker notes.
  const slideTextCache = [];
  let matches = [], matchAt = 0, lastQuery = '';
  const findUI = findControl({
    placeholder: 'Find',
    label: 'Find in slides',
    onStep: (dir) => {
      if (!matches.length) return;
      matchAt = (matchAt + dir + matches.length) % matches.length;
      findUI.setStatus(matchAt, matches.length);
      go(matches[matchAt]);
    },
    onSearch: (raw, dir = 1) => {
      const q = raw.trim().toLowerCase();
      if (!q) { lastQuery = ''; matches = []; matchAt = 0; findUI.setStatus(0, 0); ui.note(''); return; }
      if (q === lastQuery && matches.length) {
        matchAt = (matchAt + dir + matches.length) % matches.length;
        findUI.setStatus(matchAt, matches.length);
        go(matches[matchAt]);
        return;
      }
      lastQuery = q;
      matches = [];
      for (let i = 0; i < count; i++) {
        if (slideTextCache[i] === undefined) {
          let txt = (notes[i] ?? '').toLowerCase();
          try { txt += ' ' + deck.draw(i).textContent.toLowerCase(); } catch { /* ignore */ }
          slideTextCache[i] = txt;
        }
        if (slideTextCache[i].includes(q)) matches.push(i + 1);
      }
      if (!matches.length) {
        findUI.setStatus(0, 0);
        ui.note(`“${raw.trim()}” was not found.`);
        return;
      }
      ui.note('');
      const nearIdx = matches.findIndex((p) => p >= current);
      matchAt = nearIdx >= 0 ? nearIdx : 0;
      findUI.setStatus(matchAt, matches.length);
      go(matches[matchAt]);
    },
  });

  const unbind = bindShortcuts({
    onFind: () => findUI.focus(),
    onZoomIn: () => setZoom(Math.min(5, scale() * 1.2)),
    onZoomOut: () => setZoom(Math.max(0.15, scale() / 1.2)),
    onZoomFit: () => setZoom(0),
    onKey: (e) => {
      if (['INPUT', 'TEXTAREA'].includes(e.target.tagName)) return;
      if (e.key === 'ArrowLeft') { e.preventDefault(); go(current - 1); }
      else if (e.key === 'ArrowRight') { e.preventDefault(); go(current + 1); }
      else if (e.key === 'Home') { e.preventDefault(); go(1); }
      else if (e.key === 'End') { e.preventDefault(); go(count); }
    },
  });

  const navGroup = count > 1
    ? h('div', { class: 'pill-cluster pager', role: 'group', 'aria-label': 'Slide navigation' }, prevBtn, info, nextBtn)
    : info;
  ui.tools(
    thumbsBtn || null,
    navGroup,
    zoomUI.el,
    findUI.el,
  );
  layout();
  for (const p of pages) near.observe(p);
  if (keep) scroll.scrollTop = keep.top;
  count1();
  const unbindPinch = bindPinchZoom(scroll, scale, (z) => setZoom(z), 0.15, 5);
  const resized = new ResizeObserver(() => { if (!zoom) layout(); });
  resized.observe(scroll);
  return {
    place: () => ({ where: `slide ${current}`, quote: String(getSelection()).trim() }),
    keep: () => ({ page: current, top: scroll.scrollTop, zoom, showThumbs }),
    close: () => { unbind(); unbindPinch(); near.disconnect(); small.disconnect(); resized.disconnect(); deck.close(); },
  };
}
