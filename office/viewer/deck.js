import { parseDeckHtml } from '../cli/deck-parse.mjs';
import { bindPinchZoom, bindShortcuts, findControl, zoomControl } from './controls.js';
import { h } from './dom.js';

const DECK_CSP = "default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src data: blob:; media-src data: blob:; font-src data:; connect-src 'none'; form-action 'none'; base-uri 'none'";

/** Inject a strict offline CSP, fixed 1920x1080 embedded stage style, and universal slide-sync bridge. */
function sandboxedDeckDoc(rawHtml, initialIndex = 0) {
  const cspTag = `<meta http-equiv="Content-Security-Policy" content="${DECK_CSP}">`;
  const embedStyle = `<style id="chaski-embed-fix">html.chaski-embedded,html.chaski-embedded body{width:1920px!important;height:1080px!important;margin:0!important;padding:0!important;overflow:hidden!important;}html.chaski-embedded .standalone-hud,html.chaski-embedded .deck-hint,html.chaski-embedded .deck-hud,html.chaski-embedded .hint,html.chaski-embedded #hint,html.chaski-embedded #notes{display:none!important;}</style>`;
  const embedScript = `<script>document.documentElement.classList.add('chaski-embedded');</script>`;
  const bridge = `<script>(function(){
    var idx=${Number(initialIndex) || 0};
    function apply(next){
      var slides=Array.from(document.querySelectorAll('section.slide'));
      if(!slides.length)return;
      idx=Math.max(0,Math.min(slides.length-1,Number(next)||0));
      if(window.__chaskiDeck&&typeof window.__chaskiDeck.show==='function'){
        window.__chaskiDeck.show(idx);
      }else{
        slides.forEach(function(s,i){s.classList.toggle('active',i===idx);s.setAttribute('aria-hidden',i===idx?'false':'true');});
      }
      var st=document.getElementById('deck-stage');
      if(st)st.style.transform='none';
    }
    window.addEventListener('message',function(e){
      var d=e.data;
      if(!d||typeof d!=='object')return;
      if(d.type==='chaski-deck-go')apply(d.index);
      else if(d.type==='chaski-deck-mode'){document.documentElement.classList.add('chaski-embedded');apply(idx);}
    });
    if(document.readyState==='loading')document.addEventListener('DOMContentLoaded',function(){apply(idx);});
    else apply(idx);
  })();</script>`;
  let out = rawHtml;
  if (/<head\b[^>]*>/i.test(out)) {
    out = out.replace(/<head\b[^>]*>/i, (m) => `${m}${cspTag}${embedStyle}${embedScript}`);
  } else {
    out = `<!doctype html><html><head><meta charset="utf-8">${cspTag}${embedStyle}${embedScript}</head><body>${out}</body></html>`;
  }
  return /<\/body>/i.test(out) ? out.replace(/<\/body>/i, `${bridge}</body>`) : `${out}${bridge}`;
}

/** Build a lightweight static single-slide preview document for thumbnails / Next Slide HUD. */
function singleSlideDoc(rawHtml, slideIndex) {
  const html = sandboxedDeckDoc(rawHtml, slideIndex);
  const jump = `<script>window.addEventListener('DOMContentLoaded',function(){var s=document.querySelectorAll('section.slide');s.forEach(function(el,i){el.style.transition='none';el.classList.toggle('active',i===${slideIndex});el.setAttribute('aria-hidden',i===${slideIndex}?'false':'true');});});</script>`;
  return /<\/body>/i.test(html) ? html.replace(/<\/body>/i, `${jump}</body>`) : `${html}${jump}`;
}

const stripHtml = (s) => String(s ?? '').replace(/<script[\s\S]*?<\/script>/gi, ' ').replace(/<style[\s\S]*?<\/style>/gi, ' ').replace(/<[^>]+>/g, ' ').replace(/\s+/g, ' ').trim();

const formatElapsed = (sec) => {
  const m = Math.floor(sec / 60);
  const s = sec % 60;
  return `${String(m).padStart(2, '0')}:${String(s).padStart(2, '0')}`;
};

/**
 * Shows an interactive .deck.html presentation inside a strictly sandboxed iframe
 * with thumbnails, search, zoom, speaker notes, and fullscreen Presenter Mode
 * (current slide + next slide preview + live elapsed timer + speaker notes).
 */
export async function showDeckHtml(root, bytes, ui, keep) {
  const rawHtml = new TextDecoder().decode(bytes);
  const parsed = parseDeckHtml(rawHtml);
  const count = parsed.slides.length;
  if (!count) throw new Error('This deck has no <section class="slide"> slides.');

  const notes = parsed.slides.map((s) => stripHtml(s.notes || ''));
  const titles = parsed.slides.map((s, i) => {
    if (s.title) return s.title;
    const m = /<h[1-3]\b[^>]*>([\s\S]*?)<\/h[1-3]>/i.exec(s.html || '');
    return m ? stripHtml(m[1]).slice(0, 60) : `Slide ${i + 1}`;
  });
  const searchCorpus = parsed.slides.map((s, i) => `${titles[i]} ${stripHtml(s.html)} ${notes[i]}`.toLowerCase());

  let current = Math.min(Math.max(1, keep?.page ?? 1), count);
  let zoom = keep?.zoom ?? 0;
  let showThumbs = keep?.showThumbs ?? (count > 1);
  let openNotes = keep?.notes ?? notes.some(Boolean);
  let presenting = keep?.present ?? false;
  let showPresenterHud = keep?.presenterHud ?? true;
  let timerSec = 0;
  let timerHandle = null;

  // Main sandboxed stage iframe — always rendered at canonical 1920x1080 and CSS-scaled.
  const mainFrame = h('iframe', {
    class: 'deck-iframe',
    title: parsed.title || 'Slide deck',
    sandbox: 'allow-scripts',
    srcdoc: sandboxedDeckDoc(rawHtml, current - 1),
  });
  const stageBox = h('div', { class: 'deck-stage-box' }, mainFrame);
  const stageWrap = h('div', { class: 'deck-stage-wrap', tabindex: '0', 'aria-label': 'Slide stage' }, stageBox);

  // Thumbnail sidebar
  const thumbs = h('div', { class: 'thumbs deck-thumbs', role: 'navigation', 'aria-label': 'Slide list' });
  thumbs.hidden = !showThumbs || count <= 1;
  const thumbButtons = parsed.slides.map((_, i) => {
    const label = h('span', { class: 'deck-thumb-title', text: titles[i] });
    const num = h('span', { class: 'deck-thumb-num', text: String(i + 1) });
    const preview = h('iframe', {
      class: 'deck-thumb-frame',
      title: `Slide ${i + 1} preview`,
      sandbox: 'allow-scripts',
      tabindex: '-1',
      'aria-hidden': 'true',
      loading: 'lazy',
    });
    const thumbBox = h('div', { class: 'small deck-thumb-box', 'aria-hidden': 'true' }, preview);
    const btn = h('button', {
      type: 'button',
      'data-page': i + 1,
      'aria-label': `Go to slide ${i + 1}: ${titles[i]}`,
      onclick: () => go(i + 1),
    }, thumbBox, h('div', { class: 'deck-thumb-meta' }, num, label));
    return { btn, preview, thumbBox };
  });
  if (count > 1) thumbs.append(...thumbButtons.map((t) => t.btn));

  // Lazy-render thumbnails as they scroll into view
  const thumbObserver = new IntersectionObserver((entries) => {
    for (const e of entries) {
      if (!e.isIntersecting) continue;
      thumbObserver.unobserve(e.target);
      const idx = Number(e.target.dataset.page) - 1;
      const item = thumbButtons[idx];
      if (item && !item.preview.srcdoc) {
        item.preview.srcdoc = singleSlideDoc(rawHtml, idx);
      }
    }
  }, { root: thumbs, rootMargin: '300px' });
  thumbButtons.forEach((t) => thumbObserver.observe(t.btn));

  // Standard speaker notes drawer (non-presenting mode)
  const notesBox = h('div', { class: 'notes', role: 'note', 'aria-label': 'Speaker notes', tabindex: '0' });

  // Presenter HUD (shown during fullscreen Present Mode)
  const timerEl = h('span', { class: 'presenter-timer', text: '00:00' });
  const resetTimerBtn = h('button', {
    type: 'button',
    class: 'presenter-mini-btn',
    title: 'Reset timer',
    onclick: () => { timerSec = 0; timerEl.textContent = '00:00'; },
  }, 'Reset');
  const nextFrame = h('iframe', {
    class: 'presenter-next-frame',
    title: 'Next slide preview',
    sandbox: 'allow-scripts',
    tabindex: '-1',
  });
  const nextLabel = h('div', { class: 'presenter-next-label', text: 'Next slide' });
  const nextBox = h('div', { class: 'presenter-next-box' }, nextFrame);
  const hudNotes = h('div', { class: 'presenter-notes' });
  const hudToggleBtn = h('button', {
    type: 'button',
    title: 'Toggle Presenter HUD (notes, next slide, timer)',
    'aria-pressed': String(showPresenterHud),
    onclick: () => {
      showPresenterHud = !showPresenterHud;
      hudToggleBtn.setAttribute('aria-pressed', String(showPresenterHud));
      presenterHud.hidden = !presenting || !showPresenterHud;
      layout();
    },
  }, 'HUD');
  const presenterHud = h('aside', { class: 'presenter-hud', 'aria-label': 'Presenter controls', hidden: true },
    h('div', { class: 'presenter-hud-top' },
      h('span', { class: 'presenter-badge', text: 'Presenter' }),
      timerEl,
      resetTimerBtn,
    ),
    h('div', { class: 'presenter-next-wrap' }, nextLabel, nextBox),
    h('div', { class: 'presenter-notes-wrap' },
      h('div', { class: 'presenter-next-label', text: 'Speaker notes' }),
      hudNotes,
    ),
  );

  const mainRow = h('div', { class: 'slides deck-main-row' }, count > 1 ? thumbs : '', stageWrap, presenterHud);
  const col = h('div', { class: presenting ? 'column presenting deck-column' : 'column deck-column' }, mainRow, notesBox);
  root.replaceChildren(col);

  const sendToMain = (msg) => {
    try { mainFrame.contentWindow?.postMessage(msg, '*'); } catch { /* ignore */ }
  };

  const fitScale = () => {
    const pad = presenting ? 32 : 28;
    const availW = Math.max(160, stageWrap.clientWidth - pad);
    const availH = Math.max(120, stageWrap.clientHeight - pad);
    return Math.max(0.1, Math.min(availW / 1920, availH / 1080));
  };
  const scale = () => zoom || fitScale();

  const layout = () => {
    const s = scale();
    stageBox.style.width = `${Math.round(1920 * s)}px`;
    stageBox.style.height = `${Math.round(1080 * s)}px`;
    mainFrame.style.transform = `scale(${s})`;
    for (const item of thumbButtons) {
      const tw = item.thumbBox.clientWidth;
      if (tw > 0) item.preview.style.transform = `scale(${tw / 1920})`;
    }
    const nw = nextBox.clientWidth;
    if (nw > 0) nextFrame.style.transform = `scale(${nw / 1920})`;
    zoomUI.update(s, !zoom);
  };

  // Navigation bar widgets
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

  const syncUi = () => {
    if (!info.querySelector('input')) info.replaceChildren(slideLabel());
    prevBtn.disabled = current <= 1;
    nextBtn.disabled = current >= count;

    thumbs.querySelector('[aria-current]')?.removeAttribute('aria-current');
    const activeThumb = thumbButtons[current - 1]?.btn;
    if (activeThumb) {
      activeThumb.setAttribute('aria-current', 'page');
      if (activeThumb.offsetTop < thumbs.scrollTop || activeThumb.offsetTop + activeThumb.offsetHeight > thumbs.scrollTop + thumbs.clientHeight) {
        thumbs.scrollTop = Math.max(0, activeThumb.offsetTop - 8);
      }
    }

    const noteText = notes[current - 1] || 'No speaker notes for this slide.';
    notesBox.textContent = noteText;
    notesBox.hidden = presenting || !notesToggle || !openNotes;
    if (notesToggle) notesToggle.setAttribute('aria-pressed', String(openNotes));

    hudNotes.textContent = noteText;
    if (current < count) {
      nextLabel.textContent = `Next: Slide ${current + 1} — ${titles[current]}`;
      nextBox.hidden = false;
      if (presenting && showPresenterHud) {
        nextFrame.srcdoc = singleSlideDoc(rawHtml, current);
      }
    } else {
      nextLabel.textContent = 'End of presentation';
      nextBox.hidden = true;
    }
  };

  const go = (n) => {
    current = Math.min(Math.max(Number(n) || 1, 1), count);
    sendToMain({ type: 'chaski-deck-go', index: current - 1 });
    syncUi();
  };

  mainFrame.addEventListener('load', () => {
    sendToMain({ type: 'chaski-deck-mode', embedded: true });
    sendToMain({ type: 'chaski-deck-go', index: current - 1 });
  });

  // Listen to arrow/space slide updates emitted from inside the sandboxed deck iframe
  const onDeckMsg = (e) => {
    if (e.source !== mainFrame.contentWindow) return;
    const d = e.data;
    if (d?.type === 'chaski-deck-state' && Number.isInteger(d.index)) {
      const reported = d.index + 1;
      if (reported !== current && reported >= 1 && reported <= count) {
        current = reported;
        syncUi();
      }
    }
  };
  window.addEventListener('message', onDeckMsg);

  const startTimer = () => {
    stopTimer();
    timerHandle = setInterval(() => {
      timerSec++;
      timerEl.textContent = formatElapsed(timerSec);
    }, 1000);
  };
  const stopTimer = () => {
    if (timerHandle) { clearInterval(timerHandle); timerHandle = null; }
  };

  const setPresenting = (on) => {
    presenting = on;
    col.classList.toggle('presenting', presenting);
    presenterHud.hidden = !presenting || !showPresenterHud;
    hudToggleBtn.hidden = !presenting;
    presentBtn.setAttribute('aria-pressed', String(presenting));
    presentBtn.textContent = presenting ? 'Exit' : 'Present';
    presentBtn.title = presenting ? 'Exit Presenter Mode (Esc)' : 'Present fullscreen with notes & next slide';
    if (presenting) {
      thumbs.hidden = true;
      startTimer();
    } else {
      stopTimer();
      thumbs.hidden = !showThumbs || count <= 1;
    }
    syncUi();
    setTimeout(layout, 40);
  };

  const onFsChange = () => {
    if (!document.fullscreenElement && presenting) setPresenting(false);
  };
  document.addEventListener('fullscreenchange', onFsChange);

  const presentBtn = h('button', {
    type: 'button',
    title: presenting ? 'Exit Presenter Mode (Esc)' : 'Present fullscreen with notes & next slide',
    'aria-pressed': String(presenting),
    onclick: () => {
      const next = !presenting;
      setPresenting(next);
      if (next && !document.fullscreenElement && document.documentElement.requestFullscreen) {
        document.documentElement.requestFullscreen().catch(() => {});
      } else if (!next && document.fullscreenElement && document.exitFullscreen) {
        document.exitFullscreen().catch(() => {});
      }
    },
  }, presenting ? 'Exit' : 'Present');

  const notesToggle = notes.some(Boolean) && h('button', {
    type: 'button',
    title: 'Show speaker notes',
    onclick: () => { openNotes = !openNotes; syncUi(); setTimeout(layout, 20); },
  }, 'Notes');

  const thumbsBtn = count > 1 && h('button', {
    type: 'button',
    class: 'side-toggle',
    title: 'Show slide thumbnails',
    'aria-pressed': String(showThumbs),
    onclick: () => {
      showThumbs = !showThumbs;
      thumbs.hidden = !showThumbs;
      thumbsBtn.setAttribute('aria-pressed', String(showThumbs));
      setTimeout(layout, 20);
    },
  }, 'Slides');

  const setZoom = (z) => { zoom = z; layout(); };
  const zoomUI = zoomControl({
    onOut: () => setZoom(Math.max(0.15, scale() / 1.2)),
    onFit: () => setZoom(0),
    onIn: () => setZoom(Math.min(3, scale() * 1.2)),
  });

  // Search across slide titles, body text, and speaker notes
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
        if (searchCorpus[i].includes(q)) matches.push(i + 1);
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
    onZoomIn: () => setZoom(Math.min(3, scale() * 1.2)),
    onZoomOut: () => setZoom(Math.max(0.15, scale() / 1.2)),
    onZoomFit: () => setZoom(0),
    onKey: (e) => {
      if (['INPUT', 'TEXTAREA'].includes(e.target.tagName)) return;
      if (e.key === 'ArrowLeft' || e.key === 'PageUp') { e.preventDefault(); go(current - 1); }
      else if (e.key === 'ArrowRight' || e.key === 'PageDown') { e.preventDefault(); go(current + 1); }
      else if (e.key === 'Home') { e.preventDefault(); go(1); }
      else if (e.key === 'End') { e.preventDefault(); go(count); }
      else if (e.key === 'Escape' && presenting) { e.preventDefault(); setPresenting(false); }
    },
  });

  const panelGroup = thumbsBtn && notesToggle
    ? h('div', { class: 'pill-cluster view-toggles', role: 'group', 'aria-label': 'Panels' }, thumbsBtn, notesToggle)
    : thumbsBtn || notesToggle || null;
  const navGroup = count > 1
    ? h('div', { class: 'pill-cluster pager', role: 'group', 'aria-label': 'Slide navigation' }, prevBtn, info, nextBtn)
    : info;

  hudToggleBtn.hidden = !presenting;
  ui.tools(panelGroup, navGroup, zoomUI.el, findUI.el, hudToggleBtn, presentBtn);

  const unbindPinch = bindPinchZoom(stageWrap, scale, (z) => setZoom(z), 0.15, 3);
  const resized = new ResizeObserver(() => { if (!zoom) layout(); });
  resized.observe(stageWrap);

  if (presenting) setPresenting(true);
  else syncUi();
  layout();

  return {
    place: () => ({ where: `slide ${current}`, quote: '' }),
    keep: () => ({ page: current, zoom, showThumbs, notes: openNotes, present: presenting, presenterHud: showPresenterHud }),
    close: () => {
      stopTimer();
      unbind();
      unbindPinch();
      thumbObserver.disconnect();
      resized.disconnect();
      window.removeEventListener('message', onDeckMsg);
      document.removeEventListener('fullscreenchange', onFsChange);
    },
  };
}
