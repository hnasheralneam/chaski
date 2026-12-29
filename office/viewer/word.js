import { renderAsync } from 'docx-preview';
import { h } from './dom.js';

/** Shows a Word document as pages. */
export async function showWord(root, bytes, ui, keep) {
  const scroll = h('div', { class: 'scroll word', tabindex: '0', 'aria-label': 'Document' });
  const body = h('div');
  const styles = h('div');
  scroll.append(styles, body);
  root.replaceChildren(scroll);
  try {
    // Embedded web pages stay out, and pictures come as data addresses.
    await renderAsync(bytes, body, styles, { className: 'docx', inWrapper: true, breakPages: true, ignoreLastRenderedPageBreak: false, useBase64URL: true, renderAltChunks: false, renderComments: false, experimental: false });
  } catch {
    throw new Error('This document is damaged or protected and cannot be shown.');
  }
  for (const a of body.querySelectorAll('a[href]')) if (!/^(https?:|#)/i.test(a.getAttribute('href'))) a.removeAttribute('href');
  const pages = [...body.querySelectorAll('section.docx')];
  let zoom = keep?.zoom ?? 0;
  const widest = Math.max(1, ...pages.map((p) => p.offsetWidth));
  const apply = () => { body.style.zoom = zoom || Math.min(1.5, (scroll.clientWidth - 26) / widest); };
  const set = (z) => { zoom = z; apply(); };
  const now = () => Number(body.style.zoom) || 1;
  apply();
  const resized = new ResizeObserver(() => { if (!zoom) apply(); });
  resized.observe(scroll);
  scroll.scrollTop = keep?.top ?? 0;
  ui.tools(
    h('div', { class: 'group', role: 'group', 'aria-label': 'Zoom' },
      h('button', { type: 'button', 'aria-label': 'Zoom out', onclick: () => set(Math.max(0.25, now() / 1.2)) }, '−'),
      h('button', { type: 'button', onclick: () => set(0) }, 'Fit'),
      h('button', { type: 'button', 'aria-label': 'Zoom in', onclick: () => set(Math.min(4, now() * 1.2)) }, '+'),
    ),
  );
  return {
    place: () => ({ where: '', quote: String(getSelection()).trim() }),
    keep: () => ({ top: scroll.scrollTop, zoom }),
    close: () => resized.disconnect(),
  };
}
