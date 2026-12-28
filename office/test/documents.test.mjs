import assert from 'node:assert/strict';
import { readFileSync, writeFileSync } from 'node:fs';
import { test } from 'node:test';
import { strFromU8, strToU8, unzipSync, zipSync } from 'fflate';
import { PDFDocument, StandardFonts } from 'pdf-lib';
import { folder, must, office } from './helpers.mjs';

async function pdf(path, pages) {
  const doc = await PDFDocument.create();
  const font = await doc.embedFont(StandardFonts.Helvetica);
  for (const text of pages) doc.addPage([300, 200]).drawText(text, { x: 20, y: 100, font, size: 14 });
  const field = doc.getForm().createTextField('name');
  field.addToPage(doc.getPage(0), { x: 20, y: 20, width: 100, height: 20 });
  writeFileSync(path, await doc.save());
}

test('Word: create, read, and replace text that is split over runs', (t) => {
  const at = folder(t)('a.docx');
  must('word', { path: at, markdown: '# Offer\n\nDear **Ms Lee**, the price is 10 & up.\n\n- one\n- two\n\n| A | B |\n|---|---|\n| 1 | 2 |\n' });
  const text = must('read', { path: at });
  assert.match(text, /# Offer\nDear Ms Lee, the price is 10 & up\.\n- one\n- two\n\| A \| B \|/);
  must('word', { path: at, replace: [{ find: 'Dear Ms Lee, the', replace: 'Hello Sam, our' }] });
  assert.match(must('read', { path: at }), /Hello Sam, our price/);
  const r = office('word', { path: at, replace: [{ find: 'price', replace: 'cost' }, { find: 'absent', replace: 'x' }] });
  assert.match(r.err, /"absent" is not in the document/);
  assert.match(must('read', { path: at }), /our price/);
  assert.match(office('word', { path: at, markdown: 'new' }).err, /exists/);
});

test('PDF: read, merge, extract, rotate, and fill a form', async (t) => {
  const at = folder(t);
  await pdf(at('a.pdf'), ['alpha', 'beta', 'gamma']);
  await pdf(at('b.pdf'), ['delta']);
  assert.match(must('read', { path: at('a.pdf'), pages: '2' }), /^## Page 2 of 3\nbeta\n\n\[Form fields\]\nname \(text\) = ""$/);
  must('pdf', { operation: 'merge', inputs: [at('a.pdf'), at('b.pdf')], path: at('all.pdf') });
  assert.match(must('read', { path: at('all.pdf'), pages: '4' }), /Page 4 of 4\ndelta/);
  must('pdf', { operation: 'extract', inputs: [at('all.pdf')], pages: '3-', path: at('end.pdf') });
  assert.match(must('read', { path: at('end.pdf') }), /Page 1 of 2\ngamma[^]*Page 2 of 2\ndelta/);
  must('pdf', { operation: 'fill_form', path: at('a.pdf'), fields: { name: 'Sam' } });
  assert.match(must('read', { path: at('a.pdf'), pages: '1' }), /name \(text\) = "Sam"/);
  must('pdf', { operation: 'rotate', path: at('a.pdf'), pages: '1' });
  assert.equal((await PDFDocument.load(readFileSync(at('a.pdf')))).getPage(0).getRotation().angle, 90);
  assert.match(office('pdf', { operation: 'extract', path: at('a.pdf'), pages: '9' }).err, /does not name pages/);
  assert.match(office('pdf', { operation: 'fill_form', path: at('a.pdf'), fields: { nope: 1 } }).err, /the fields are: name/);
});

test('documents that try to use up memory or declare entities are refused', (t) => {
  const at = folder(t);
  must('word', { path: at('a.docx'), markdown: 'hi' });
  const parts = unzipSync(new Uint8Array(readFileSync(at('a.docx'))));
  const xml = strFromU8(parts['word/document.xml']);
  parts['word/document.xml'] = strToU8(xml.replace(/^<\?xml[^>]*\?>/, '$&<!DOCTYPE x [<!ENTITY a "aaaa">]>'));
  writeFileSync(at('b.docx'), zipSync(parts));
  assert.match(office('read', { path: at('b.docx') }).err, /document type declaration/);
});

test('without LibreOffice a preview falls back to the text', (t) => {
  const at = folder(t)('a.docx');
  must('word', { path: at, markdown: 'hello' });
  const got = JSON.parse(must('preview', { path: at }));
  assert.match(got.text, /hello/);
  assert.match(got.why, /Install LibreOffice/);
});
