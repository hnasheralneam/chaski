import assert from 'node:assert/strict';
import { readFileSync, writeFileSync } from 'node:fs';
import { test } from 'node:test';
import { strFromU8, strToU8, unzipSync, zipSync } from 'fflate';
import * as XLSX from 'xlsx';
import { folder, must, office } from './helpers.mjs';

test('ODT: create from Markdown, read, replace across spans, and fallback preview without LibreOffice', (t) => {
  const at = folder(t)('report.odt');
  must('word', {
    path: at,
    markdown: '# Proposal\n\nDear **Ms Lee**, the price is 10 & up.\n\n- alpha\n- beta\n\n| Item | Qty |\n| --- | --- |\n| Widget | 3 |\n',
  });

  // Confirm ODF packaging spec: mimetype is present and valid.
  const parts = unzipSync(new Uint8Array(readFileSync(at)));
  assert.equal(strFromU8(parts.mimetype), 'application/vnd.oasis.opendocument.text');
  assert.ok(parts['META-INF/manifest.xml']);
  assert.ok(parts['content.xml']);
  assert.ok(parts['styles.xml']);

  const text = must('read', { path: at });
  assert.match(text, /# Proposal/);
  assert.match(text, /Dear Ms Lee, the price is 10 & up\./);
  assert.match(text, /- alpha\n- beta/);
  assert.match(text, /\| Item \| Qty \|/);
  assert.match(text, /\| Widget \| 3 \|/);

  // Replace text spanning across plain and bold runs.
  must('word', { path: at, replace: [{ find: 'Dear Ms Lee, the', replace: 'Hello Sam, our' }] });
  assert.match(must('read', { path: at }), /Hello Sam, our price is 10 & up\./);

  // Missing text fails without modifying the file.
  const fail = office('word', { path: at, replace: [{ find: 'price', replace: 'cost' }, { find: 'missing', replace: 'x' }] });
  assert.equal(fail.ok, false);
  assert.match(fail.err, /"missing" is not in the document/);
  assert.match(must('read', { path: at }), /our price/);

  // Refuses to overwrite existing file with markdown.
  assert.match(office('word', { path: at, markdown: 'new' }).err, /exists/);

  // Without LibreOffice, preview falls back to extracted text.
  const prev = JSON.parse(must('preview', { path: at }, { noOffice: true }));
  assert.match(prev.text, /Hello Sam, our price/);
  assert.match(prev.why, /Install LibreOffice/);
});

test('ODS: create, edit cells (types, formulas, bold), append rows, add sheets, and read back', (t) => {
  const at = folder(t)('budget.ods');
  must('sheet', {
    path: at,
    add_sheets: ['Q1'],
    edits: [
      { sheet: 'Q1', cell: 'A1', value: 'Item', bold: true },
      { sheet: 'Q1', cell: 'B1', value: 'Cost', bold: true },
      { sheet: 'Q1', cell: 'A2', value: 'Hosting' },
      { sheet: 'Q1', cell: 'B2', value: 120 },
      { sheet: 'Q1', cell: 'A3', value: 'Active' },
      { sheet: 'Q1', cell: 'B3', value: true },
      { sheet: 'Q1', cell: 'A4', value: 'Date' },
      { sheet: 'Q1', cell: 'B4', value: '2026-12-30' },
      { sheet: 'Q1', cell: 'A5', value: 'Total', bold: true },
      { sheet: 'Q1', cell: 'B5', formula: '=SUM(B2:B2)' },
    ],
  });

  const parts = unzipSync(new Uint8Array(readFileSync(at)));
  assert.equal(strFromU8(parts.mimetype), 'application/vnd.oasis.opendocument.spreadsheet');
  const content = strFromU8(parts['content.xml']);
  assert.match(content, /of:=SUM\(\[\.B2:\.B2\]\)/);

  // Append rows and add another sheet.
  must('sheet', {
    path: at,
    add_sheets: ['Notes'],
    append_rows: [{ sheet: 'Q1', rows: [['Domain', 15]] }],
  });

  const text = must('read', { path: at, sheet: 'Q1' });
  assert.match(text, /Sheets: Q1/);
  assert.match(text, /Notes/);
  assert.match(text, /Hosting\t120/);
  assert.match(text, /Domain\t15/);

  // Verify SheetJS can parse the saved ODS directly.
  const wb = XLSX.read(readFileSync(at), { type: 'buffer', cellFormula: true });
  assert.deepEqual(wb.SheetNames, ['Q1', 'Notes']);
  assert.equal(wb.Sheets.Q1.A1.v, 'Item');
  assert.equal(wb.Sheets.Q1.B2.v, 120);
  assert.equal(wb.Sheets.Q1.B3.v, true);
  assert.equal(wb.Sheets.Q1.A6.v, 'Domain');
  assert.equal(wb.Sheets.Q1.B6.v, 15);
});

test('ODS: edits cells inside repeated rows and columns without corrupting neighbors', (t) => {
  const at = folder(t)('repeated.ods');
  const content = `<?xml version="1.0" encoding="UTF-8"?>
<office:document-content xmlns:office="urn:oasis:names:tc:opendocument:xmlns:office:1.0" xmlns:table="urn:oasis:names:tc:opendocument:xmlns:table:1.0" xmlns:text="urn:oasis:names:tc:opendocument:xmlns:text:1.0" office:version="1.2">
  <office:body><office:spreadsheet>
    <table:table table:name="Sheet1">
      <table:table-column table:number-columns-repeated="5"/>
      <table:table-row table:number-rows-repeated="3">
        <table:table-cell office:value-type="string" table:number-columns-repeated="4"><text:p>keep</text:p></table:table-cell>
      </table:table-row>
    </table:table>
  </office:spreadsheet></office:body>
</office:document-content>`;
  const manifest = `<?xml version="1.0" encoding="UTF-8"?>
<manifest:manifest xmlns:manifest="urn:oasis:names:tc:opendocument:xmlns:manifest:1.0" manifest:version="1.2">
  <manifest:file-entry manifest:full-path="/" manifest:version="1.2" manifest:media-type="application/vnd.oasis.opendocument.spreadsheet"/>
  <manifest:file-entry manifest:full-path="content.xml" manifest:media-type="text/xml"/>
  <manifest:file-entry manifest:full-path="styles.xml" manifest:media-type="text/xml"/>
</manifest:manifest>`;
  const styles = `<?xml version="1.0" encoding="UTF-8"?><office:document-styles xmlns:office="urn:oasis:names:tc:opendocument:xmlns:office:1.0" office:version="1.2"><office:styles/></office:document-styles>`;
  writeFileSync(at, zipSync({
    mimetype: [strToU8('application/vnd.oasis.opendocument.spreadsheet'), { level: 0 }],
    'META-INF/manifest.xml': strToU8(manifest),
    'styles.xml': strToU8(styles),
    'content.xml': strToU8(content),
  }));

  must('sheet', { path: at, edits: [{ cell: 'C2', value: 'changed' }] });

  const wb = XLSX.read(readFileSync(at), { type: 'buffer' });
  assert.equal(wb.Sheets.Sheet1.A1.v, 'keep');
  assert.equal(wb.Sheets.Sheet1.B2.v, 'keep');
  assert.equal(wb.Sheets.Sheet1.C2.v, 'changed');
  assert.equal(wb.Sheets.Sheet1.D2.v, 'keep');
  assert.equal(wb.Sheets.Sheet1.C3.v, 'keep');
});

test('ODP: create, read, replace, update notes, add/delete/reorder, and fallback preview', (t) => {
  const at = folder(t)('deck.odp');
  must('slides', {
    path: at,
    accent: '#2A7F62',
    slides: [
      { title: 'Q4 Review', subtitle: 'Summary of results', notes: 'Welcome everyone.' },
      { title: 'Revenue grew 18%', text: '- North: up 20%\n- South: up 15%', table: [['Region', 'Growth'], ['North', '20%']] },
      { title: 'Next steps', text: 'Ship v2 in January.' },
    ],
  });

  const parts = unzipSync(new Uint8Array(readFileSync(at)));
  assert.equal(strFromU8(parts.mimetype), 'application/vnd.oasis.opendocument.presentation');

  let text = must('read', { path: at });
  assert.match(text, /## Slide 1\n# Q4 Review/);
  assert.match(text, /\[Notes\] Welcome everyone\./);
  assert.match(text, /\| Region \| Growth \|/);
  assert.match(text, /## Slide 3\n# Next steps/);

  // Replace text in-place
  must('slides', { path: at, replace: [{ find: 'up 20%', replace: 'up 24%', slide: 2 }] });
  assert.match(must('read', { path: at }), /North: up 24%/);

  // Update notes only
  must('slides', { path: at, slides: [{ number: 1, notes: 'Updated speaker note.' }] });
  assert.match(must('read', { path: at }), /\[Notes\] Updated speaker note\./);

  // Reorder slides: swap 2 and 3
  must('slides', { path: at, order: [1, 3, 2] });
  text = must('read', { path: at });
  assert.ok(text.indexOf('Next steps') < text.indexOf('Revenue grew 18%'));

  // Delete slide 2 (now 'Next steps')
  must('slides', { path: at, delete: '2' });
  text = must('read', { path: at });
  assert.doesNotMatch(text, /Next steps/);
  assert.match(text, /Revenue grew 18%/);

  // Fallback preview without LibreOffice
  const prev = JSON.parse(must('preview', { path: at }, { noOffice: true }));
  assert.match(prev.text, /Q4 Review/);
  assert.match(prev.why, /Install LibreOffice/);
});

test('ODF templates (.ott, .ots, .otp) are supported for create, read, and edit', (t) => {
  const dir = folder(t);
  const ott = dir('memo.ott');
  must('word', { path: ott, markdown: '# Memo\n\nTemplate body.' });
  assert.match(must('read', { path: ott }), /Template body\./);

  const ots = dir('calc.ots');
  must('sheet', { path: ots, edits: [{ cell: 'A1', value: 42 }] });
  assert.match(must('read', { path: ots }), /42/);

  const otp = dir('deck.otp');
  must('slides', { path: otp, slides: [{ title: 'Template Deck' }] });
  assert.match(must('read', { path: otp }), /Template Deck/);
});

test('ODF round-trip export with LibreOffice when installed', (t) => {
  const dir = folder(t);
  const ods = dir('roundtrip.ods');
  must('sheet', {
    path: ods,
    edits: [
      { cell: 'A1', value: 10 },
      { cell: 'A2', value: 20 },
      { cell: 'A3', formula: '=SUM(A1:A2)' },
    ],
  }, { noOffice: false });

  // LibreOffice should evaluate the formula and export to PDF cleanly.
  const pdfOut = dir('roundtrip.pdf');
  const res = office('export', { input: ods, path: pdfOut }, { noOffice: false });
  if (res.ok) {
    assert.ok(readFileSync(pdfOut).length > 100);
    const read = must('read', { path: ods });
    assert.match(read, /30/);
  }
});
