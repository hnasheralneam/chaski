// Headless Chrome rendering, visual QA auditing, PDF export, PNG export,
// and editable PPTX export (DOM geometry -> pptxgenjs) for .deck.html decks.
// Uses Node 22's built-in WebSocket + Chrome DevTools Protocol (zero Playwright dep).
import { spawn } from 'node:child_process';
import { existsSync } from 'node:fs';
import { mkdir, mkdtemp, readFile, rm, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join, resolve } from 'node:path';
import { pathToFileURL } from 'node:url';
import PptxGenJS from 'pptxgenjs';
import { parseDeckHtml } from './deck-html.mjs';

const CHROME_CANDIDATES = [
  process.env.CHASKI_CHROME,
  process.env.CHROME_PATH,
  '/usr/bin/google-chrome',
  '/usr/bin/chromium',
  '/usr/bin/chromium-browser',
  '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome',
].filter(Boolean);

export function findChrome() {
  for (const p of CHROME_CANDIDATES) {
    if (existsSync(p)) return p;
  }
  return null;
}

const wait = (ms) => new Promise((r) => setTimeout(r, ms));

async function withChrome(htmlPath, fn) {
  const chrome = findChrome();
  if (!chrome) {
    throw new Error('Headless Chrome/Chromium is not installed on the server. Install it for visual QA (deck_check) and PDF/PPTX export (e.g. apt install chromium, dnf install chromium, or set CHASKI_CHROME).');
  }
  const userDataDir = await mkdtemp(join(tmpdir(), 'chaski-deck-chrome-'));
  const args = [
    '--headless=new',
    '--disable-gpu',
    '--no-sandbox',
    '--disable-dev-shm-usage',
    '--hide-scrollbars',
    '--mute-audio',
    '--disable-background-networking',
    '--disable-component-update',
    '--disable-sync',
    '--disable-default-apps',
    '--window-size=1920,1080',
    '--remote-debugging-port=0',
    `--user-data-dir=${userDataDir}`,
    'about:blank',
  ];
  const proc = spawn(chrome, args, { stdio: ['ignore', 'ignore', 'pipe'] });
  let port = 0;
  let stderr = '';
  const portPromise = new Promise((res, rej) => {
    const timer = setTimeout(() => rej(new Error(`Chrome did not start within 15s: ${stderr.slice(0, 300)}`)), 15000);
    proc.stderr.on('data', (chunk) => {
      stderr += chunk.toString();
      const m = /DevTools listening on ws:\/\/127\.0\.0\.1:(\d+)\//.exec(stderr);
      if (m) {
        port = Number(m[1]);
        clearTimeout(timer);
        res(port);
      }
    });
    proc.once('exit', (code) => {
      clearTimeout(timer);
      if (!port) rej(new Error(`Chrome exited early (${code}): ${stderr.slice(0, 300)}`));
    });
  });

  let ws;
  try {
    await portPromise;
    const targets = await (await fetch(`http://127.0.0.1:${port}/json/list`)).json();
    const page = targets.find((t) => t.type === 'page') || targets[0];
    if (!page?.webSocketDebuggerUrl) throw new Error('Could not attach to Chrome page target.');

    ws = new WebSocket(page.webSocketDebuggerUrl);
    await new Promise((res, rej) => {
      ws.addEventListener('open', res, { once: true });
      ws.addEventListener('error', () => rej(new Error('WebSocket connection to Chrome failed.')), { once: true });
    });

    let seq = 0;
    const pending = new Map();
    const consoleErrors = [];
    ws.addEventListener('message', (ev) => {
      const msg = JSON.parse(String(ev.data));
      if (msg.id && pending.has(msg.id)) {
        const { res, rej } = pending.get(msg.id);
        pending.delete(msg.id);
        if (msg.error) rej(new Error(msg.error.message || 'CDP error'));
        else res(msg.result);
      } else if (msg.method === 'Runtime.exceptionThrown') {
        consoleErrors.push(msg.params?.exceptionDetails?.text || 'Uncaught exception');
      } else if (msg.method === 'Runtime.consoleAPICalled' && msg.params?.type === 'error') {
        consoleErrors.push((msg.params.args || []).map((a) => a.value ?? a.description ?? '').join(' ').trim());
      }
    });

    const send = (method, params = {}) => new Promise((res, rej) => {
      const id = ++seq;
      pending.set(id, { res, rej });
      ws.send(JSON.stringify({ id, method, params }));
    });
    const evaluate = async (expression) => {
      const r = await send('Runtime.evaluate', { expression, returnByValue: true, awaitPromise: true });
      if (r.exceptionDetails) throw new Error(r.exceptionDetails.text || 'Script evaluation failed');
      return r.result?.value;
    };

    await send('Page.enable');
    await send('Runtime.enable');
    await send('Emulation.setDeviceMetricsOverride', { width: 1920, height: 1080, deviceScaleFactor: 1, mobile: false });

    const fileUrl = `${pathToFileURL(resolve(htmlPath)).href}?embed=1`;
    await send('Page.navigate', { url: fileUrl });
    // Wait until document & deck runtime are ready.
    for (let i = 0; i < 60; i++) {
      const ready = await evaluate('document.readyState === "complete" && (document.querySelectorAll("section.slide").length > 0)').catch(() => false);
      if (ready) break;
      await wait(100);
    }
    await evaluate('document.fonts && document.fonts.ready ? document.fonts.ready.then(() => true) : true').catch(() => {});
    await wait(120);

    return await fn({ send, evaluate, consoleErrors });
  } finally {
    try { ws?.close(); } catch { /* ignore */ }
    try { proc.kill('SIGTERM'); } catch { /* ignore */ }
    await wait(80);
    try { proc.kill('SIGKILL'); } catch { /* ignore */ }
    await rm(userDataDir, { recursive: true, force: true }).catch(() => {});
  }
}

const AUDIT_SLIDE_FN = (slideIndex) => `(() => {
  const slides = Array.from(document.querySelectorAll('section.slide'));
  const slide = slides[${slideIndex}];
  if (!slide) return { issues: ['Slide not found'] };
  const issues = [];
  const sRect = slide.getBoundingClientRect();
  const scaleX = sRect.width / 1920 || 1;
  const scaleY = sRect.height / 1080 || 1;

  if (slide.scrollHeight > slide.clientHeight + 4) {
    issues.push('vertical overflow (' + slide.scrollHeight + 'px > ' + slide.clientHeight + 'px)');
  }
  if (slide.scrollWidth > slide.clientWidth + 4) {
    issues.push('horizontal overflow (' + slide.scrollWidth + 'px > ' + slide.clientWidth + 'px)');
  }

  // Check broken images
  for (const img of slide.querySelectorAll('img')) {
    if (!img.complete || img.naturalWidth === 0) {
      issues.push('broken image: ' + (img.getAttribute('alt') || img.getAttribute('src')?.slice(0, 40) || 'unnamed'));
    }
  }

  // Check out-of-bounds leaf blocks & tiny readable text
  const seenOverflow = new Set();
  for (const el of slide.querySelectorAll('h1,h2,h3,h4,p,li,td,th,.card,.kpi,.callout,.code,table,svg')) {
    const style = getComputedStyle(el);
    if (style.display === 'none' || style.visibility === 'hidden' || Number(style.opacity) === 0) continue;
    const r = el.getBoundingClientRect();
    if (r.width === 0 || r.height === 0) continue;
    const relRight = (r.right - sRect.left) / scaleX;
    const relBottom = (r.bottom - sRect.top) / scaleY;
    const relLeft = (r.left - sRect.left) / scaleX;
    const relTop = (r.top - sRect.top) / scaleY;
    const tag = el.tagName.toLowerCase();
    if (relRight > 1928 || relBottom > 1088 || relLeft < -8 || relTop < -8) {
      const key = tag + ':' + Math.round(relRight) + ':' + Math.round(relBottom);
      if (!seenOverflow.has(key) && issues.length < 12) {
        seenOverflow.add(key);
        issues.push('element clipped/out-of-bounds (' + tag + ' "' + (el.textContent || '').trim().slice(0, 28) + '")');
      }
    }
    if (['p', 'li', 'td'].includes(tag) && (el.textContent || '').trim().length > 0) {
      const fs = parseFloat(style.fontSize);
      if (fs > 0 && fs < 15) {
        issues.push('small text (' + Math.round(fs) + 'px on ' + tag + ')');
      }
    }
  }

  // Approximate contrast check on main headings & paragraphs
  const parseRgb = (s) => {
    const m = /rgba?\\((\\d+),\\s*(\\d+),\\s*(\\d+)(?:,\\s*([\\d.]+))?\\)/.exec(s || '');
    return m ? [Number(m[1]), Number(m[2]), Number(m[3]), m[4] === undefined ? 1 : Number(m[4])] : null;
  };
  const lum = ([r, g, b]) => {
    const f = (v) => { v /= 255; return v <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4; };
    return 0.2126 * f(r) + 0.7152 * f(g) + 0.0722 * f(b);
  };
  const bgOf = (el) => {
    let cur = el;
    while (cur && cur !== document.documentElement) {
      const c = parseRgb(getComputedStyle(cur).backgroundColor);
      if (c && c[3] >= 0.85) return c;
      cur = cur.parentElement;
    }
    return parseRgb(getComputedStyle(slide).backgroundColor) || [255, 255, 255, 1];
  };
  const lowContrast = [];
  for (const el of slide.querySelectorAll('h1,h2,h3,p')) {
    if (!(el.textContent || '').trim()) continue;
    const fg = parseRgb(getComputedStyle(el).color);
    const bg = bgOf(el);
    if (!fg || !bg) continue;
    const l1 = lum(fg), l2 = lum(bg);
    const ratio = (Math.max(l1, l2) + 0.05) / (Math.min(l1, l2) + 0.05);
    const min = el.tagName === 'P' ? 4.2 : 2.8;
    if (ratio < min) lowContrast.push(el.tagName.toLowerCase() + ' (' + ratio.toFixed(1) + ':1)');
  }
  if (lowContrast.length) issues.push('low contrast: ' + lowContrast.slice(0, 3).join(', '));

  const titleEl = slide.querySelector('h1,h2,h3');
  return {
    number: ${slideIndex + 1},
    title: slide.dataset.title || (titleEl ? titleEl.textContent.trim().slice(0, 80) : '(no title)'),
    issues: Array.from(new Set(issues)).slice(0, 8),
  };
})()`;

/**
 * Renders every slide at 1920x1080 in headless Chrome, audits overflow/bounds/contrast/images,
 * and optionally saves PNG screenshots.
 */
export async function checkDeck(htmlPath, { screenshots = true, outDir } = {}) {
  const dir = screenshots ? (outDir ? resolve(outDir) : await mkdtemp(join(tmpdir(), 'chaski-deck-qa-'))) : null;
  if (dir) await mkdir(dir, { recursive: true });

  return withChrome(htmlPath, async ({ send, evaluate, consoleErrors }) => {
    const count = await evaluate('document.querySelectorAll("section.slide").length');
    const slides = [];
    for (let i = 0; i < count; i++) {
      await evaluate(`window.__chaskiDeck ? window.__chaskiDeck.show(${i}) : document.querySelectorAll("section.slide").forEach((s,k)=>s.classList.toggle("active",k===${i}))`);
      await wait(120);
      const report = await evaluate(AUDIT_SLIDE_FN(i));
      if (dir) {
        const shot = await send('Page.captureScreenshot', { format: 'png', captureBeyondViewport: false });
        const file = join(dir, `slide-${String(i + 1).padStart(2, '0')}.png`);
        await writeFile(file, Buffer.from(shot.data, 'base64'));
        report.screenshot = file;
      }
      slides.push(report);
    }
    return {
      count,
      outDir: dir,
      consoleErrors: [...new Set(consoleErrors)].slice(0, 10),
      issueCount: slides.reduce((n, s) => n + s.issues.length, 0) + consoleErrors.length,
      slides,
    };
  });
}

/** Pixel-perfect 16:9 PDF export via Chrome printToPDF (no LibreOffice needed). */
export async function exportDeckPdf(htmlPath) {
  return withChrome(htmlPath, async ({ send, evaluate }) => {
    await evaluate('document.documentElement.classList.add("chaski-pdf"); document.documentElement.classList.add("chaski-embedded");');
    await wait(100);
    const pdf = await send('Page.printToPDF', {
      printBackground: true,
      preferCSSPageSize: true,
      marginTop: 0,
      marginBottom: 0,
      marginLeft: 0,
      marginRight: 0,
      paperWidth: 20, // 1920px / 96dpi
      paperHeight: 11.25, // 1080px / 96dpi
    });
    return new Uint8Array(Buffer.from(pdf.data, 'base64'));
  });
}

const EXTRACT_DOM_FN = (slideIndex) => `(() => {
  const slide = document.querySelectorAll('section.slide')[${slideIndex}];
  if (!slide) return null;
  const sRect = slide.getBoundingClientRect();
  const sx = 1920 / (sRect.width || 1920);
  const sy = 1080 / (sRect.height || 1080);

  const toHex = (c) => {
    const m = /rgba?\\((\\d+),\\s*(\\d+),\\s*(\\d+)(?:,\\s*([\\d.]+))?\\)/.exec(c || '');
    if (!m) return null;
    if (m[4] !== undefined && Number(m[4]) < 0.08) return null;
    return [m[1], m[2], m[3]].map((n) => Number(n).toString(16).padStart(2, '0')).join('').toUpperCase();
  };
  const rectOf = (el) => {
    const r = el.getBoundingClientRect();
    return { x: (r.left - sRect.left) * sx, y: (r.top - sRect.top) * sy, w: r.width * sx, h: r.height * sy };
  };

  const bg = toHex(getComputedStyle(slide).backgroundColor) || 'FFFFFF';
  const shapes = [];
  const texts = [];
  const images = [];

  // Cards, callouts, badges, table headers/cells as native shapes
  for (const el of slide.querySelectorAll('.card,.kpi,.callout,.badge,.divider,table th,table td,pre.code')) {
    const st = getComputedStyle(el);
    if (st.display === 'none' || st.visibility === 'hidden' || Number(st.opacity) === 0) continue;
    const fill = toHex(st.backgroundColor);
    const border = toHex(st.borderTopColor);
    const bw = parseFloat(st.borderTopWidth) || 0;
    const br = parseFloat(st.borderTopLeftRadius) || 0;
    if (!fill && bw === 0) continue;
    const box = rectOf(el);
    if (box.w < 2 || box.h < 2) continue;
    shapes.push({ ...box, fill, border: bw > 0 ? border : null, bw, br });
  }

  // Leaf text elements (headings, paragraphs, list items, KPIs, badges, table cells, code)
  const seenText = new Set();
  const walkText = (el) => {
    const st = getComputedStyle(el);
    if (st.display === 'none' || st.visibility === 'hidden' || Number(st.opacity) === 0) return;
    if (el.tagName === 'SVG' || el.tagName === 'svg') return;
    const hasElementTextChild = Array.from(el.children).some((c) => ['P','H1','H2','H3','H4','LI','UL','OL','TABLE','DIV','PRE'].includes(c.tagName));
    if (hasElementTextChild && !['TD','TH','PRE','LI'].includes(el.tagName)) {
      for (const c of el.children) walkText(c);
      return;
    }
    const text = (el.innerText || el.textContent || '').trim();
    if (!text) return;
    const box = rectOf(el);
    if (box.w < 4 || box.h < 4) return;
    const key = text.slice(0, 40) + ':' + Math.round(box.x) + ':' + Math.round(box.y);
    if (seenText.has(key)) return;
    seenText.add(key);
    const fontFamily = (st.fontFamily || 'Arial').split(',')[0].replace(/["']/g, '').trim() || 'Arial';
    const fontSize = Math.max(8, (parseFloat(st.fontSize) || 20) * 0.5625); // 1920px -> 13.333in (960pt)
    const bold = Number(st.fontWeight) >= 600 || st.fontWeight === 'bold';
    const italic = st.fontStyle === 'italic';
    const align = ['center', 'right', 'justify'].includes(st.textAlign) ? st.textAlign : 'left';
    const color = toHex(st.color) || '111827';
    const isCode = el.tagName === 'PRE';
    texts.push({ ...box, text: isCode ? (el.textContent || '').trim() : text, fontFamily, fontSize, bold, italic, align, color, mono: isCode });
  };
  for (const child of slide.children) walkText(child);

  // Embedded raster images
  for (const img of slide.querySelectorAll('img')) {
    if (!img.complete || img.naturalWidth === 0) continue;
    const box = rectOf(img);
    if (box.w < 4 || box.h < 4) continue;
    images.push({ ...box, src: img.src });
  }

  // Record bounding boxes for inline SVGs & canvases so Node can rasterize them crisply
  const vectorBoxes = [];
  for (const vec of slide.querySelectorAll('svg, canvas')) {
    if (vec.closest('button') || vec.closest('.standalone-hud')) continue;
    const box = rectOf(vec);
    if (box.w < 24 || box.h < 24) continue;
    vectorBoxes.push(box);
  }

  return { bg, shapes, texts, images, vectorBoxes, notes: slide.dataset.notes || '' };
})()`;

/**
 * Editable .pptx export from .deck.html:
 * Walks computed DOM geometry in headless Chrome and emits native PowerPoint shapes,
 * editable text boxes, embedded images, speaker notes, and crisp rasterized SVG/chart layers.
 */
export async function exportDeckPptx(htmlPath) {
  const raw = await readFile(htmlPath, 'utf8');
  const parsed = parseDeckHtml(raw);
  const pptx = new PptxGenJS();
  pptx.layout = 'LAYOUT_WIDE'; // 13.333in x 7.5in (exact 16:9 match for 1920x1080)
  pptx.title = parsed.title || 'Presentation';

  const toIn = (px) => px / 144; // 1920 / 13.3333 = 144

  await withChrome(htmlPath, async ({ send, evaluate }) => {
    const count = await evaluate('document.querySelectorAll("section.slide").length');
    for (let i = 0; i < count; i++) {
      await evaluate(`window.__chaskiDeck ? window.__chaskiDeck.show(${i}) : document.querySelectorAll("section.slide").forEach((s,k)=>s.classList.toggle("active",k===${i}))`);
      await wait(120);
      const data = await evaluate(EXTRACT_DOM_FN(i));
      if (!data) continue;

      const slide = pptx.addSlide();
      slide.background = { color: data.bg };

      // 1. Background / card shapes
      for (const sh of data.shapes) {
        const opts = {
          x: toIn(sh.x),
          y: toIn(sh.y),
          w: toIn(sh.w),
          h: toIn(sh.h),
        };
        if (sh.fill) opts.fill = { color: sh.fill };
        if (sh.border && sh.bw > 0) opts.line = { color: sh.border, pt: Math.max(0.5, sh.bw * 0.5625) };
        else opts.line = { type: 'none' };
        const shapeType = sh.br >= 6 ? pptx.ShapeType.roundRect : pptx.ShapeType.rect;
        if (sh.br >= 6) opts.rectRadius = Math.min(0.25, sh.br / 144);
        slide.addShape(shapeType, opts);
      }

      // 2. Crisp rasterized captures of inline <svg> / <canvas> charts & diagrams
      for (const vb of data.vectorBoxes) {
        try {
          const clip = {
            x: Math.max(0, vb.x),
            y: Math.max(0, vb.y),
            width: Math.min(1920 - Math.max(0, vb.x), vb.w),
            height: Math.min(1080 - Math.max(0, vb.y), vb.h),
            scale: 2,
          };
          if (clip.width < 10 || clip.height < 10) continue;
          const shot = await send('Page.captureScreenshot', { format: 'png', clip });
          slide.addImage({
            data: `data:image/png;base64,${shot.data}`,
            x: toIn(clip.x),
            y: toIn(clip.y),
            w: toIn(clip.width),
            h: toIn(clip.height),
          });
        } catch { /* skip non-capturable vector */ }
      }

      // 3. Data-URI raster images
      for (const img of data.images) {
        if (!/^data:image\//i.test(img.src)) continue;
        slide.addImage({
          data: img.src,
          x: toIn(img.x),
          y: toIn(img.y),
          w: toIn(img.w),
          h: toIn(img.h),
        });
      }

      // 4. Native editable text boxes
      for (const t of data.texts) {
        slide.addText(t.text, {
          x: toIn(t.x),
          y: toIn(t.y),
          w: Math.max(0.2, toIn(t.w) + 0.08),
          h: Math.max(0.18, toIn(t.h) + 0.04),
          fontFace: t.mono ? 'Consolas' : t.fontFamily,
          fontSize: t.fontSize,
          bold: t.bold,
          italic: t.italic,
          align: t.align,
          color: t.color,
          margin: 0,
          valign: 'top',
          fit: 'shrink',
        });
      }

      if (data.notes) slide.addNotes(data.notes);
    }
  });

  return new Uint8Array(await pptx.write({ outputType: 'nodebuffer' }));
}
