// Reads PDF text with pdf.js, and rearranges pages and fills forms with pdf-lib.
import { PDFCheckBox, PDFDocument, PDFDropdown, PDFOptionList, PDFRadioGroup, PDFTextField, degrees } from 'pdf-lib';

const TYPES = { text: PDFTextField, checkbox: PDFCheckBox, radio: PDFRadioGroup, dropdown: PDFDropdown, list: PDFOptionList };

/** Page numbers from a list such as "1-3,7,10-", counted from 0. */
export function pageList(spec, count) {
  if (spec == null || spec === '') return [...Array(count).keys()];
  return String(spec).split(',').flatMap((part) => {
    const m = /^\s*(\d+)\s*(?:(-)\s*(\d*)\s*)?$/.exec(part);
    const from = Number(m?.[1]), to = m?.[2] ? Number(m[3] || count) : from;
    if (!m || from < 1 || to > count || from > to) throw new Error(`"${part.trim()}" does not name pages of this document, which has ${count}`);
    return Array.from({ length: to - from + 1 }, (_, i) => from - 1 + i);
  });
}

export async function readPdf(bytes, pages) {
  globalThis.pdfjsWorker = await import('pdfjs-dist/legacy/build/pdf.worker.mjs');
  const { getDocument, VerbosityLevel } = await import('pdfjs-dist/legacy/build/pdf.mjs');
  let doc;
  try {
    doc = await getDocument({ data: bytes.slice(), useSystemFonts: true, isEvalSupported: false, verbosity: VerbosityLevel.ERRORS }).promise;
  } catch (e) {
    throw new Error(e.name === 'PasswordException' ? 'the PDF is protected with a password' : `the PDF cannot be read: ${e.message}`);
  }
  const out = [], empty = [];
  for (const i of pageList(pages, doc.numPages)) {
    const { items } = await (await doc.getPage(i + 1)).getTextContent();
    let text = '', y = null;
    for (const it of items) {
      if (it.str === undefined) continue;
      if (y !== null && Math.abs(it.transform[5] - y) > 2 && !text.endsWith('\n')) text += '\n';
      y = it.transform[5];
      text += it.str + (it.hasEOL ? '\n' : '');
    }
    if (!text.trim()) empty.push(i + 1);
    out.push(`## Page ${i + 1} of ${doc.numPages}\n${text.trim() || '(no text: scanned or only pictures)'}`);
  }
  await doc.loadingTask.destroy();
  return { text: out.join('\n\n'), empty, count: out.length };
}

const load = async (bytes) => {
  try {
    return await PDFDocument.load(bytes);
  } catch (e) {
    throw new Error(/encrypt/i.test(e.message) ? 'the PDF is protected, so it cannot be changed' : `the PDF cannot be read: ${e.message}`);
  }
};

export async function formFields(bytes) {
  const doc = await load(bytes);
  return doc.getForm().getFields().map((f) => {
    const value = f instanceof PDFTextField ? f.getText() ?? '' : f instanceof PDFCheckBox ? f.isChecked() : f instanceof PDFRadioGroup ? f.getSelected() ?? '' : f.getSelected?.().join(', ') ?? '';
    const type = Object.entries(TYPES).find(([, c]) => f instanceof c)?.[0] ?? 'other';
    return { name: f.getName(), type, value, options: f.getOptions?.() };
  });
}

/** Runs one operation on the input files and returns the new PDF with a line on what was done. */
export async function editPdf(operation, inputs, { pages, degrees: turn = 90, fields = {} }) {
  if (!inputs.length) throw new Error('inputs needs at least one PDF');
  if (operation !== 'merge' && inputs.length > 1) throw new Error(`${operation} works on one PDF at a time`);
  const first = await load(inputs[0]);
  const count = first.getPageCount();
  const copy = async (sources) => {
    const out = await PDFDocument.create();
    for (const [doc, list] of sources) for (const p of await out.copyPages(doc, list)) out.addPage(p);
    return out;
  };
  let out = first, done;
  switch (operation) {
    case 'merge': {
      const docs = [first];
      for (const b of inputs.slice(1)) docs.push(await load(b));
      out = await copy(docs.map((d) => [d, d.getPageIndices()]));
      done = `merged ${docs.length} files into ${out.getPageCount()} pages`;
      break;
    }
    case 'extract':
      if (!pages) throw new Error('pages is required');
      out = await copy([[first, pageList(pages, count)]]);
      done = `took pages ${pages} of ${count}`;
      break;
    case 'delete_pages': {
      if (!pages) throw new Error('pages is required');
      const gone = new Set(pageList(pages, count));
      if (gone.size === count) throw new Error('that would delete every page');
      [...gone].sort((a, b) => b - a).forEach((i) => out.removePage(i));
      done = `deleted ${gone.size} of ${count} pages`;
      break;
    }
    case 'rotate':
      if (turn % 90) throw new Error('degrees must be a multiple of 90');
      for (const i of pageList(pages, count)) { const p = out.getPage(i); p.setRotation(degrees((((p.getRotation().angle + turn) % 360) + 360) % 360)); }
      done = `turned pages ${pages || `1-${count}`} by ${turn} degrees`;
      break;
    case 'fill_form': {
      const form = out.getForm(), names = form.getFields().map((f) => f.getName());
      for (const [name, value] of Object.entries(fields)) {
        if (!names.includes(name)) throw new Error(`there is no field "${name}"; the fields are: ${names.join(', ') || 'none'}`);
        const f = form.getField(name);
        if (f instanceof PDFTextField) f.setText(value == null ? '' : String(value));
        else if (f instanceof PDFCheckBox) value ? f.check() : f.uncheck();
        else if (f instanceof PDFRadioGroup || f instanceof PDFDropdown || f instanceof PDFOptionList) f.select(value);
        else throw new Error(`the field "${name}" cannot be filled in`);
      }
      done = `filled in ${Object.keys(fields).length} fields`;
      break;
    }
    default: throw new Error(`unknown operation "${operation}"`);
  }
  try {
    return { bytes: await out.save(), done };
  } catch (e) {
    throw new Error(/WinAnsi/.test(e.message) ? 'the form font has no glyph for one of the characters, so the form was not filled in' : e.message);
  }
}
