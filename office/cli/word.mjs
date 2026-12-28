// Reads, changes, and creates Word documents, and reads PowerPoint files.
import { marked } from 'marked';
import { AlignmentType, Document, ExternalHyperlink, HeadingLevel, LevelFormat, Packer, Paragraph, Table, TableCell, TableRow, TextRun, WidthType } from 'docx';
import { Package, els, kid, kids, text } from './zip.mjs';

const partsOf = (zip) => Object.keys(zip.parts).filter((p) => /^word\/(document|header\d*|footer\d*|footnotes|endnotes)\.xml$/.test(p));

/** The visible text of a paragraph, without that of paragraphs in text boxes inside it. */
function runsOf(p) {
  const own = (n) => { for (let e = n.parentNode; e; e = e.parentNode) if (e.localName === 'p' && e.namespaceURI === p.namespaceURI) return e === p; return false; };
  return els(p, 't').filter((t) => t.namespaceURI === p.namespaceURI && own(t));
}

function paragraphText(p) {
  let out = '';
  const walk = (n) => {
    for (const c of kids(n)) {
      if (c.localName === 't') out += text(c);
      else if (c.localName === 'tab') out += '\t';
      else if (c.localName === 'br' || c.localName === 'cr') out += '\n';
      else if (!['pPr', 'rPr', 'del', 'instrText', 'Fallback'].includes(c.localName)) walk(c);
    }
  };
  walk(p);
  return out;
}

export function readDocx(bytes) {
  const zip = new Package(bytes);
  if (!zip.has('word/document.xml')) throw new Error('this is not a .docx document');
  const lines = [];
  const block = (node) => {
    for (const c of kids(node)) {
      if (c.localName === 'p') {
        const style = kid(kid(c, 'pPr') ?? c, 'pStyle')?.getAttribute('w:val') ?? '';
        const level = /^heading\s*(\d)/i.exec(style)?.[1] ?? (/^title$/i.test(style) ? 1 : 0);
        const list = kid(kid(c, 'pPr') ?? c, 'numPr') ? '- ' : '';
        lines.push((level ? `${'#'.repeat(Number(level))} ` : list) + paragraphText(c));
      } else if (c.localName === 'tbl') {
        kids(c, 'tr').forEach((r, i) => {
          const cells = kids(r, 'tc').map((t) => els(t, 'p').map(paragraphText).join(' ').replaceAll('|', '\\|'));
          lines.push(`| ${cells.join(' | ')} |`);
          if (i === 0) lines.push(`|${' --- |'.repeat(cells.length)}`);
        });
      } else if (['sdt', 'sdtContent', 'ins', 'customXml'].includes(c.localName)) block(c);
    }
  };
  block(els(zip.xml('word/document.xml'), 'body')[0]);
  return lines.join('\n');
}

export function readPptx(bytes) {
  const zip = new Package(bytes);
  if (!zip.has('ppt/presentation.xml')) throw new Error('this is not a .pptx presentation');
  const rels = zip.rels('ppt/presentation.xml');
  const para = (path) => els(zip.xml(path), 'p').map((p) => els(p, 't').map(text).join('')).filter((t) => t.trim());
  return els(zip.xml('ppt/presentation.xml'), 'sldId').map((s, i) => {
    const path = rels.get(s.getAttribute('r:id'))?.path;
    const notes = [...zip.rels(path).values()].find((r) => r.type === 'notesSlide');
    const said = notes ? para(notes.path).filter((t) => !/^\d+$/.test(t)) : [];
    return `## Slide ${i + 1}\n${para(path).join('\n')}${said.length ? `\n[Notes] ${said.join('\n')}` : ''}`;
  }).join('\n\n');
}

/** Replaces text wherever it stands, also where Word has split it over runs. It takes the format of its first letter. */
export function replaceInDocx(bytes, replacements) {
  const zip = new Package(bytes);
  if (!zip.has('word/document.xml')) throw new Error('this is not a .docx document');
  const log = [];
  for (const { find, replace } of replacements) {
    if (!find) throw new Error('find is empty');
    let count = 0;
    for (const path of partsOf(zip)) {
      for (const p of els(zip.xml(path), 'p')) {
        const runs = runsOf(p);
        const whole = runs.map(text).join('');
        const hits = [];
        for (let i = whole.indexOf(find); i >= 0; i = whole.indexOf(find, i + find.length)) hits.push(i);
        for (const start of hits.reverse()) {
          let at = 0, put = false;
          for (const t of runs) {
            const s = text(t), from = Math.max(0, start - at), to = Math.min(s.length, start + find.length - at);
            at += s.length;
            if (from >= s.length || to <= 0) continue;
            t.textContent = s.slice(0, from) + (put ? '' : replace) + s.slice(to);
            t.setAttribute('xml:space', 'preserve');
            put = true;
          }
          count++;
        }
        if (hits.length) zip.touch(path);
      }
    }
    if (!count) throw new Error(`"${find}" is not in the document, so nothing was changed. Text to find has to lie within one paragraph and match exactly.`);
    log.push({ find, replace, count });
  }
  return { bytes: zip.bytes(), log };
}

const HEADINGS = [HeadingLevel.HEADING_1, HeadingLevel.HEADING_2, HeadingLevel.HEADING_3, HeadingLevel.HEADING_4, HeadingLevel.HEADING_5, HeadingLevel.HEADING_6];
const unescape = (s) => s.replace(/&(amp|lt|gt|quot|#39);/g, (_, e) => ({ amp: '&', lt: '<', gt: '>', quot: '"', '#39': "'" })[e]);

function inline(tokens = [], style = {}) {
  return tokens.flatMap((t) => {
    switch (t.type) {
      case 'strong': return inline(t.tokens, { ...style, bold: true });
      case 'em': return inline(t.tokens, { ...style, italics: true });
      case 'del': return inline(t.tokens, { ...style, strike: true });
      case 'codespan': return [new TextRun({ ...style, text: unescape(t.text), font: 'Consolas' })];
      case 'br': return [new TextRun({ ...style, break: 1 })];
      case 'link': return /^(https?|mailto):/i.test(t.href) ? [new ExternalHyperlink({ link: t.href, children: inline(t.tokens, { ...style, style: 'Hyperlink' }) })] : inline(t.tokens, style);
      default: return t.tokens ? inline(t.tokens, style) : [new TextRun({ ...style, text: unescape(t.text ?? t.raw ?? '') })];
    }
  });
}

/** A new document from Markdown: headings, lists, tables, quotes, code, and links. */
export async function docxFromMarkdown(markdown) {
  let lists = 0;
  const cell = (c, bold) => new TableCell({ margins: { top: 60, bottom: 60, left: 100, right: 100 }, children: [new Paragraph({ children: inline(c.tokens, bold ? { bold: true } : {}) })] });
  const blocks = (tokens, extra = {}) => tokens.flatMap((t) => {
    switch (t.type) {
      case 'heading': return [new Paragraph({ heading: HEADINGS[t.depth - 1], children: inline(t.tokens) })];
      case 'paragraph': return [new Paragraph({ spacing: { after: 160 }, ...extra, children: inline(t.tokens) })];
      case 'text': return [new Paragraph({ ...extra, children: inline(t.tokens ?? [t]) })];
      case 'blockquote': return blocks(t.tokens, { indent: { left: 480 } });
      case 'code': return t.text.split('\n').map((l) => new Paragraph({ children: [new TextRun({ text: l, font: 'Consolas', size: 20 })] }));
      case 'hr': return [new Paragraph({ thematicBreak: true })];
      case 'table': return [new Table({ width: { size: 100, type: WidthType.PERCENTAGE }, rows: [new TableRow({ tableHeader: true, children: t.header.map((c) => cell(c, true)) }), ...t.rows.map((r) => new TableRow({ children: r.map((c) => cell(c)) }))] }), new Paragraph({})];
      case 'list': return list(t, 0, ++lists);
      default: return [];
    }
  });
  const list = (t, level, instance) => t.items.flatMap((item) => item.tokens.flatMap((c, i) => (c.type === 'list'
    ? list(c, Math.min(level + 1, 3), ++lists)
    : blocks([c], i === 0 ? { numbering: { reference: t.ordered ? 'numbers' : 'bullets', level, instance }, spacing: { after: 60 } } : { indent: { left: 720 * (level + 1) } }))));
  const levels = (format, sign) => [0, 1, 2, 3].map((level) => ({ level, format, text: sign(level), alignment: AlignmentType.LEFT, style: { paragraph: { indent: { left: 720 * (level + 1), hanging: 360 } } } }));
  const doc = new Document({
    styles: { default: { document: { run: { font: 'Calibri', size: 22 } } } },
    numbering: { config: [
      { reference: 'bullets', levels: levels(LevelFormat.BULLET, (l) => ['•', '◦', '▪', '•'][l]) },
      { reference: 'numbers', levels: levels(LevelFormat.DECIMAL, (l) => `%${l + 1}.`) },
    ] },
    sections: [{ children: blocks(marked.lexer(markdown)) }],
  });
  return new Uint8Array(await Packer.toArrayBuffer(doc));
}
