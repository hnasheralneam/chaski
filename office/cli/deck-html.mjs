// Core engine for self-contained .deck.html presentations.
// Slides live as <section class="slide" data-notes="..."> inside a 1920x1080 stage.
import { readFile } from 'node:fs/promises';
import { extname, resolve } from 'node:path';
import { extractSections, isDeckHtml, parseDeckHtml, stripTags } from './deck-parse.mjs';
import { normalizeTheme, themeCss } from './deck-themes.mjs';
import { pageList } from './pdf.mjs';

export { isDeckHtml, parseDeckHtml };

const MIME = {
  '.png': 'image/png',
  '.jpg': 'image/jpeg',
  '.jpeg': 'image/jpeg',
  '.gif': 'image/gif',
  '.webp': 'image/webp',
  '.svg': 'image/svg+xml',
};

const escAttr = (s) => String(s ?? '').replace(/&/g, '&amp;').replace(/"/g, '&quot;').replace(/</g, '&lt;').replace(/>/g, '&gt;');
const escHtml = (s) => String(s ?? '').replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;');

const STANDALONE_SCRIPT = `(() => {
  const stage = document.getElementById('deck-stage');
  const slides = Array.from(document.querySelectorAll('section.slide'));
  const counter = document.getElementById('hud-count');
  const prevBtn = document.getElementById('hud-prev');
  const nextBtn = document.getElementById('hud-next');
  let index = 0;

  function fit() {
    if (!stage || document.documentElement.classList.contains('chaski-pdf')) return;
    if (document.documentElement.classList.contains('chaski-embedded')) {
      stage.style.transform = 'none';
      return;
    }
    const vw = window.innerWidth, vh = window.innerHeight;
    const scale = Math.min(vw / 1920, vh / 1080);
    stage.style.transform = 'scale(' + scale + ')';
  }

  function show(next) {
    if (!slides.length) return;
    const clamped = Math.max(0, Math.min(slides.length - 1, next));
    if (clamped !== index && slides[index]) {
      const old = slides[index];
      old.classList.remove('active');
      old.classList.add('leaving');
      setTimeout(() => old.classList.remove('leaving'), 380);
    }
    index = clamped;
    slides.forEach((s, i) => {
      s.classList.toggle('active', i === index);
      s.setAttribute('aria-hidden', i === index ? 'false' : 'true');
    });
    if (counter) counter.textContent = (index + 1) + ' / ' + slides.length;
    if (prevBtn) prevBtn.disabled = index <= 0;
    if (nextBtn) nextBtn.disabled = index >= slides.length - 1;
    try {
      window.parent.postMessage({ type: 'chaski-deck-state', index, total: slides.length, notes: slides[index]?.dataset.notes || '' }, '*');
    } catch {}
  }

  window.addEventListener('message', (e) => {
    const d = e.data;
    if (!d || typeof d !== 'object') return;
    if (d.type === 'chaski-deck-go') show(Number(d.index) || 0);
    else if (d.type === 'chaski-deck-mode') {
      document.documentElement.classList.toggle('chaski-embedded', Boolean(d.embedded));
      fit();
    } else if (d.type === 'chaski-deck-ping') {
      show(index);
    }
  });

  window.addEventListener('keydown', (e) => {
    if (['INPUT', 'TEXTAREA', 'SELECT'].includes(e.target?.tagName)) return;
    if (e.key === 'ArrowRight' || e.key === 'PageDown' || e.key === ' ') { e.preventDefault(); show(index + 1); }
    else if (e.key === 'ArrowLeft' || e.key === 'PageUp') { e.preventDefault(); show(index - 1); }
    else if (e.key === 'Home') { e.preventDefault(); show(0); }
    else if (e.key === 'End') { e.preventDefault(); show(slides.length - 1); }
  });

  prevBtn?.addEventListener('click', () => show(index - 1));
  nextBtn?.addEventListener('click', () => show(index + 1));
  window.addEventListener('resize', fit);

  // Support #slide=N or ?slide=N on load (used by Chrome QA & direct links)
  const hashMatch = /slide=(\\d+)/i.exec(location.hash || '') || /slide=(\\d+)/i.exec(location.search || '');
  const initial = hashMatch ? Math.max(0, Number(hashMatch[1]) - 1) : 0;
  if (/embed=1/i.test(location.search || '')) document.documentElement.classList.add('chaski-embedded');
  fit();
  show(initial);
  window.__chaskiDeck = { show, fit, count: () => slides.length, current: () => index };
})();`;

function slideTitleOf(slide) {
  if (slide.title) return slide.title;
  const h = /<h[1-3]\b[^>]*>([\s\S]*?)<\/h[1-3]>/i.exec(slide.html || '');
  return h ? stripTags(h[1]).slice(0, 120) : '(no title)';
}

function renderSection(s, i) {
  const cls = ['slide', ...(s.classes ? s.classes.split(/\s+/).filter(Boolean) : [])];
  if (i === 0) cls.push('active');
  const attrs = [`class="${escAttr(Array.from(new Set(cls)).join(' '))}"`, `data-slide="${i + 1}"`];
  if (s.title) attrs.push(`data-title="${escAttr(s.title)}"`);
  if (s.notes) attrs.push(`data-notes="${escAttr(s.notes)}"`);
  if (s.transition) attrs.push(`data-transition="${escAttr(s.transition)}"`);
  const body = String(s.html ?? '').trim();
  // If the caller passed a full <section class="slide">...</section>, unwrap its inner content gracefully.
  const wrapped = /^\s*<section\b[^>]*\bclass\s*=\s*["'][^"']*\bslide\b/i.test(body);
  if (wrapped) {
    const inner = extractSections(body)[0];
    if (inner) {
      return renderSection({
        html: inner.html,
        classes: s.classes || inner.classes,
        title: s.title || inner.title,
        notes: s.notes ?? inner.notes,
        transition: s.transition || inner.transition,
      }, i);
    }
  }
  return `  <section ${attrs.join(' ')}>\n${body}\n  </section>`;
}

export function buildDeckHtml({ title = 'Presentation', theme = 'dark-tech', css = '', script = '', slides = [] }) {
  const safeTheme = normalizeTheme(theme);
  const renderedSlides = slides.map((s, i) => renderSection(s, i)).join('\n');
  const customCssBlock = css?.trim() ? `\n<style id="chaski-custom-css">\n${css.trim()}\n</style>` : '';
  const customScriptBlock = script?.trim() ? `\n<script id="chaski-custom-script">\n${script.trim()}\n</script>` : '';

  return `<!doctype html>
<html lang="en" data-chaski-theme="${escAttr(safeTheme)}">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<meta name="chaski-theme" content="${escAttr(safeTheme)}">
<title>${escHtml(title)}</title>
<style id="chaski-theme-css">
${themeCss(safeTheme)}
</style>${customCssBlock}
</head>
<body>
<div class="deck-root">
  <div class="deck-stage" id="deck-stage">
${renderedSlides}
  </div>
</div>
<div class="standalone-hud" aria-label="Slide controls">
  <button id="hud-prev" type="button" aria-label="Previous slide">‹</button>
  <span id="hud-count">1 / ${Math.max(1, slides.length)}</span>
  <button id="hud-next" type="button" aria-label="Next slide">›</button>
</div>
<script id="chaski-deck-runtime">
${STANDALONE_SCRIPT}
</script>${customScriptBlock}
</body>
</html>
`;
}

export function readDeckHtml(raw) {
  const deck = parseDeckHtml(raw);
  const header = `# ${deck.title} (theme: ${deck.theme}, ${deck.slides.length} slide${deck.slides.length === 1 ? '' : 's'})`;
  const body = deck.slides.map((s, i) => {
    const title = slideTitleOf(s);
    const preview = stripTags(s.html).slice(0, 420);
    const hasSvg = /<svg\b/i.test(s.html);
    const hasImg = /<img\b/i.test(s.html);
    const hasTable = /<table\b/i.test(s.html);
    const hasCanvas = /<canvas\b/i.test(s.html);
    const tags = [hasSvg && 'svg', hasImg && 'image', hasTable && 'table', hasCanvas && 'chart'].filter(Boolean);
    return [
      `## Slide ${i + 1}: ${title}${tags.length ? ` [${tags.join(', ')}]` : ''}`,
      preview || '(visual slide)',
      s.notes ? `[Notes] ${s.notes}` : '',
    ].filter(Boolean).join('\n');
  }).join('\n\n');
  return `${header}\n\n${body}`;
}

export function editDeckHtml(oldRaw, { title, theme, css, script, slides = [], at, delete: gone, order }) {
  const base = oldRaw ? parseDeckHtml(oldRaw) : { title: 'Presentation', theme: 'dark-tech', css: '', script: '', slides: [] };
  const log = [];
  const next = [...base.slides];
  const count = next.length;

  if (!oldRaw && !slides.some((s) => s.number === undefined)) {
    throw new Error('a new presentation needs slides');
  }
  if (order && (slides.length || gone)) {
    throw new Error('order goes by itself: first add or delete slides, then order them');
  }

  const nextTitle = title ?? base.title;
  const nextTheme = theme ? normalizeTheme(theme) : base.theme;
  const nextCss = css !== undefined ? String(css) : base.css;
  const nextScript = script !== undefined ? String(script) : base.script;
  if (oldRaw && theme && theme !== base.theme) log.push({ after: `Theme: ${nextTheme}` });
  if (oldRaw && title && title !== base.title) log.push({ after: `Title: ${nextTitle}` });
  if (oldRaw && css !== undefined) log.push({ after: 'Updated custom CSS' });
  if (oldRaw && script !== undefined) log.push({ after: 'Updated custom script' });

  const slideAt = (n, what) => {
    if (!Number.isInteger(n) || n < 1 || n > count) {
      throw new Error(`${what} ${n} is not a slide of this presentation, which has ${count}`);
    }
    return n - 1;
  };

  const removed = gone ? [...new Set(pageList(gone, count))] : [];
  const changing = slides.filter((s) => s.number !== undefined);
  const adding = slides.filter((s) => s.number === undefined);
  for (const s of changing) {
    if (removed.includes(slideAt(s.number, 'number'))) {
      throw new Error(`slide ${s.number} is both changed and deleted`);
    }
  }
  if (new Set(changing.map((s) => s.number)).size < changing.length) {
    throw new Error('each slide can be changed once at a time');
  }
  if (gone && removed.length === count && !adding.length) {
    throw new Error('a presentation needs at least one slide');
  }

  // Apply updates to existing slides.
  for (const s of changing) {
    const idx = s.number - 1;
    const prev = next[idx];
    if (s.html !== undefined) {
      const updated = {
        html: s.html,
        classes: s.classes ?? prev.classes,
        title: s.title ?? '',
        notes: s.notes ?? prev.notes,
        transition: s.transition ?? prev.transition,
      };
      next[idx] = updated;
      log.push({ before: `Slide ${s.number}: ${slideTitleOf(prev)}`, after: `Slide ${s.number}: ${slideTitleOf(updated)}` });
    } else if (s.notes !== undefined || s.title !== undefined || s.classes !== undefined || s.transition !== undefined) {
      next[idx] = {
        ...prev,
        notes: s.notes ?? prev.notes,
        title: s.title ?? prev.title,
        classes: s.classes ?? prev.classes,
        transition: s.transition ?? prev.transition,
      };
      log.push({ after: `Slide ${s.number}: updated metadata/notes` });
    } else {
      throw new Error(`nothing is given for slide ${s.number}`);
    }
  }

  // Delete slides (highest index first so earlier indexes stay stable).
  for (const idx of [...removed].sort((a, b) => b - a)) {
    log.push({ before: `Slide ${idx + 1}: ${slideTitleOf(next[idx])}` });
    next.splice(idx, 1);
  }

  // Insert new slides.
  if (at !== undefined && (!Number.isInteger(at) || at < 1 || at > next.length + 1)) {
    throw new Error(`at has to be from 1 to ${next.length + 1}`);
  }
  const insertAt = at === undefined ? next.length : at - 1;
  const builtNew = adding.map((s, i) => {
    if (!s.html) throw new Error('each added slide needs html');
    const item = {
      html: s.html,
      classes: s.classes ?? '',
      title: s.title ?? '',
      notes: s.notes ?? '',
      transition: s.transition ?? '',
    };
    log.push({ after: `Slide ${insertAt + i + 1}: ${slideTitleOf(item)}` });
    return item;
  });
  next.splice(insertAt, 0, ...builtNew);

  // Reorder slides.
  let finalSlides = next;
  if (order) {
    if (order.length !== count || new Set(order).size !== count) {
      throw new Error(`order has to name each of the ${count} slides once`);
    }
    finalSlides = order.map((n) => next[slideAt(n, 'order:')]);
    log.push({ after: `Order: ${order.join(', ')}` });
  }

  return {
    html: buildDeckHtml({ title: nextTitle, theme: nextTheme, css: nextCss, script: nextScript, slides: finalSlides }),
    log,
    count: finalSlides.length,
    title: nextTitle,
    theme: nextTheme,
  };
}

/**
 * Inlines local <img src="..."> files as data: URIs so .deck.html works offline
 * and inside Chaski's sandboxed iframe CSP. Warns on external http(s) URLs.
 */
export async function inlineLocalAssets(html, baseDir) {
  const warnings = [];
  const srcRe = /(<img\b[^>]*?\bsrc\s*=\s*)(["'])([^"']+)\2/gi;
  const matches = [...String(html).matchAll(srcRe)];
  if (!matches.length) return { html, warnings };

  let out = String(html);
  const replacements = new Map();
  for (const m of matches) {
    const rawSrc = m[3];
    if (replacements.has(rawSrc)) continue;
    if (/^data:/i.test(rawSrc) || /^blob:/i.test(rawSrc)) continue;
    if (/^https?:\/\//i.test(rawSrc)) {
      warnings.push(`External image URL "${rawSrc}" will be blocked inside the offline sandboxed viewer; download and embed it locally.`);
      continue;
    }
    try {
      const target = resolve(baseDir, rawSrc);
      const mime = MIME[extname(target).toLowerCase()];
      if (!mime) {
        warnings.push(`Unsupported image format for "${rawSrc}".`);
        continue;
      }
      const bytes = await readFile(target);
      replacements.set(rawSrc, `data:${mime};base64,${bytes.toString('base64')}`);
    } catch {
      warnings.push(`Could not inline local image "${rawSrc}".`);
    }
  }
  out = out.replace(srcRe, (full, prefix, quote, src) => {
    const data = replacements.get(src);
    return data ? `${prefix}${quote}${data}${quote}` : full;
  });
  return { html: out, warnings };
}
