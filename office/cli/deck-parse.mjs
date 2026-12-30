// Pure browser-safe parser for .deck.html presentations (no Node built-ins).

export const unescHtml = (s) => String(s ?? '')
  .replace(/&quot;/g, '"')
  .replace(/&#39;/g, "'")
  .replace(/&lt;/g, '<')
  .replace(/&gt;/g, '>')
  .replace(/&amp;/g, '&');

export const stripTags = (html) => unescHtml(String(html ?? '').replace(/<script[\s\S]*?<\/script>/gi, ' ').replace(/<style[\s\S]*?<\/style>/gi, ' ').replace(/<[^>]+>/g, ' ').replace(/\s+/g, ' ').trim());

const getAttr = (attrs, name) => {
  const re = new RegExp(`(?:^|\\s)${name}\\s*=\\s*(?:"([^"]*)"|'([^']*)'|([^\\s>]+))`, 'i');
  const m = re.exec(attrs);
  return m ? unescHtml(m[1] ?? m[2] ?? m[3] ?? '') : undefined;
};

/** Extract ordered <section class="slide"> blocks even when slides contain nested sections. */
export function extractSections(bodyHtml) {
  const slides = [];
  const openRe = /<section\b([^>]*)>/gi;
  let match;
  while ((match = openRe.exec(bodyHtml)) !== null) {
    const attrs = match[1] || '';
    const cls = getAttr(attrs, 'class') || '';
    if (!/\bslide\b/.test(cls)) continue;
    const start = match.index;
    const innerStart = openRe.lastIndex;
    let depth = 1;
    let pos = innerStart;
    const tagRe = /<\/?section\b[^>]*>/gi;
    tagRe.lastIndex = innerStart;
    let tm;
    let innerEnd = bodyHtml.length;
    let end = bodyHtml.length;
    while ((tm = tagRe.exec(bodyHtml)) !== null) {
      if (tm[0].startsWith('</')) {
        depth--;
        if (depth === 0) {
          innerEnd = tm.index;
          end = tagRe.lastIndex;
          break;
        }
      } else if (!tm[0].endsWith('/>')) {
        depth++;
      }
      pos = tagRe.lastIndex;
    }
    const inner = bodyHtml.slice(innerStart, innerEnd).trim();
    const extraClasses = cls.split(/\s+/).filter((c) => c && c !== 'slide' && c !== 'active' && c !== 'leaving');
    slides.push({
      raw: bodyHtml.slice(start, end),
      html: inner,
      classes: extraClasses.join(' '),
      notes: getAttr(attrs, 'data-notes') ?? '',
      title: getAttr(attrs, 'data-title') ?? '',
      transition: getAttr(attrs, 'data-transition') ?? '',
    });
    openRe.lastIndex = Math.max(end, pos);
  }
  return slides;
}

export function isDeckHtml(text) {
  return /<section\b[^>]*\bclass\s*=\s*["'][^"']*\bslide\b/i.test(String(text ?? ''));
}

export function parseDeckHtml(raw) {
  const html = String(raw ?? '');
  const titleMatch = /<title>([\s\S]*?)<\/title>/i.exec(html);
  const title = titleMatch ? unescHtml(titleMatch[1]).trim() : 'Presentation';
  const themeMatch = /data-chaski-theme="([^"]+)"/i.exec(html) || /<meta\s+name="chaski-theme"\s+content="([^"]+)"/i.exec(html);
  const theme = themeMatch ? themeMatch[1] : 'dark-tech';
  const cssMatch = /<style\s+id="chaski-custom-css">([\s\S]*?)<\/style>/i.exec(html);
  const css = cssMatch ? cssMatch[1].trim() : '';
  const scriptMatch = /<script\s+id="chaski-custom-script">([\s\S]*?)<\/script>/i.exec(html);
  const script = scriptMatch ? scriptMatch[1].trim() : '';
  const slides = extractSections(html);
  return { title, theme, css, script, slides };
}
