import assert from 'node:assert/strict';
import { readFileSync, writeFileSync } from 'node:fs';
import { test } from 'node:test';
import { strFromU8, strToU8, unzipSync, zipSync } from 'fflate';
import * as XLSX from 'xlsx';
import { folder, must, office } from './helpers.mjs';

const parts = (path) => unzipSync(new Uint8Array(readFileSync(path)));
const values = (path, sheet = 'Data') => Object.fromEntries(Object.entries(XLSX.read(readFileSync(path), { cellFormula: true, cellNF: true, sheetStubs: true }).Sheets[sheet]).filter(([k]) => k[0] !== '!'));

/** A workbook with what other libraries lose: a chart, macros, a table, shared formulas, and styles. */
function rich(path) {
  must('sheet', { path, add_sheets: ['Data', 'Other'], append_rows: [{ sheet: 'Data', rows: [['Item', 'Price', 'Twice'], ['Pen', 2, ''], ['Ink', 5, ''], ['Pad', 7, '']] }, { sheet: 'Other', rows: [['=SUM(Data!B2:B4)']] }] });
  const p = parts(path);
  const edit = (name, fn) => { p[name] = strToU8(fn(strFromU8(p[name]))); };
  edit('xl/worksheets/sheet1.xml', (s) => s
    .replace(/<c r="C2"\/>/, '<c r="C2"><f t="shared" ref="C2:C4" si="0">B2*2</f><v>4</v></c>')
    .replace(/<c r="C3"\/>/, '<c r="C3"><f t="shared" si="0"/><v>10</v></c>')
    .replace(/<c r="C4"\/>/, '<c r="C4"><f t="shared" si="0"/><v>14</v></c>')
    .replace('</sheetData>', '</sheetData><mergeCells count="1"><mergeCell ref="E1:F2"/></mergeCells><tableParts count="1"><tablePart xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" r:id="rId1"/></tableParts>'));
  p['xl/worksheets/_rels/sheet1.xml.rels'] = strToU8('<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/table" Target="../tables/table1.xml"/></Relationships>');
  p['xl/tables/table1.xml'] = strToU8('<table xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" id="1" name="T" displayName="T" ref="A1:C4"><autoFilter ref="A1:C4"/><tableColumns count="3"><tableColumn id="1" name="Item"/><tableColumn id="2" name="Price"/><tableColumn id="3" name="Twice"/></tableColumns></table>');
  edit('[Content_Types].xml', (s) => s.replace('</Types>', '<Override PartName="/xl/tables/table1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.table+xml"/></Types>'));
  p['xl/charts/chart1.xml'] = strToU8('<c:chartSpace xmlns:c="http://schemas.openxmlformats.org/drawingml/2006/chart"/>');
  p['xl/pivotTables/pivotTable1.xml'] = strToU8('<pivotTableDefinition/>');
  p['xl/vbaProject.bin'] = new Uint8Array([0xd0, 0xcf, 1, 2, 3]);
  writeFileSync(path, zipSync(p));
}

test('an edit leaves every other part of the workbook as it was', (t) => {
  const at = folder(t)('a.xlsx');
  rich(at);
  const before = parts(at);
  must('sheet', { path: at, edits: [{ sheet: 'Data', cell: 'A2', value: 'Pencil' }] });
  const after = parts(at);
  assert.deepEqual(Object.keys(after).sort(), Object.keys(before).sort());
  const changed = Object.keys(before).filter((k) => Buffer.compare(Buffer.from(before[k]), Buffer.from(after[k])));
  assert.deepEqual(changed.filter((k) => !/worksheets\/sheet\d|workbook\.xml$/.test(k)), []);
  assert.equal(values(at).A2.v, 'Pencil');
});

test('replacing the first cell of a shared formula keeps the others working', (t) => {
  const at = folder(t)('a.xlsx');
  rich(at);
  must('sheet', { path: at, edits: [{ sheet: 'Data', cell: 'C2', value: 99 }] });
  const v = values(at);
  assert.equal(v.C2.v, 99);
  assert.equal(v.C2.f, undefined);
  assert.equal(v.C3.f, 'B3*2');
  assert.equal(v.C4.f, 'B4*2');
});

test('results of formulas are never left out of date', (t) => {
  const at = folder(t)('a.xlsx');
  rich(at);
  const out = must('sheet', { path: at, edits: [{ sheet: 'Data', cell: 'B2', value: 100 }] });
  assert.match(out, /-Data!B2: 2\n\+Data!B2: 100/);
  assert.match(out, /worked out when the file is opened/);
  assert.doesNotMatch(strFromU8(parts(at)['xl/worksheets/sheet1.xml']), /<v>4<\/v>/);
  assert.match(strFromU8(parts(at)['xl/workbook.xml']), /fullCalcOnLoad="1"/);
});

test('new rows continue the table and its formats', (t) => {
  const at = folder(t)('a.xlsx');
  rich(at);
  must('sheet', { path: at, edits: [{ sheet: 'Data', cell: 'B4', format: '0.00' }] });
  must('sheet', { path: at, append_rows: [{ sheet: 'Data', rows: [['Cap', 3, '=B5*2']] }] });
  assert.match(strFromU8(parts(at)['xl/tables/table1.xml']), /ref="A1:C5".*autoFilter ref="A1:C5"/);
  const v = values(at);
  assert.equal(v.B5.w, '3.00');
  assert.equal(v.C5.f, 'B5*2');
});

test('dates, booleans, bold, and emptied cells', (t) => {
  const at = folder(t)('a.xlsx');
  must('sheet', { path: at, append_rows: [{ rows: [['2026-03-31', true, 'x', 'gone']] }] });
  must('sheet', { path: at, edits: [{ cell: 'C1', bold: true }, { cell: 'D1', value: null }] });
  const v = values(at, 'Sheet1');
  assert.equal(v.A1.w, '2026-03-31');
  assert.equal(v.B1.v, true);
  assert.equal(v.C1.v, 'x');
  assert.equal(v.D1?.v, undefined);
  assert.match(strFromU8(parts(at)['xl/styles.xml']), /<font><b\/>/);
});

test('edits that would do damage are refused and change nothing', (t) => {
  const at = folder(t)('a.xlsx');
  rich(at);
  const before = readFileSync(at);
  for (const [edit, why] of [
    [{ sheet: 'Data', cell: 'F2', value: 1 }, /merged cells E1:F2; change E1/],
    [{ sheet: 'Nope', cell: 'A1', value: 1 }, /the sheets are: Data, Other/],
    [{ sheet: 'Data', cell: 'ZZZZ1', value: 1 }, /not a cell/],
  ]) {
    const r = office('sheet', { path: at, edits: [{ sheet: 'Data', cell: 'A1', value: 'first' }, edit] });
    assert.equal(r.ok, false);
    assert.match(r.err, why);
  }
  assert.deepEqual(readFileSync(at), before);
  const bad = folder(t)('b.xlsx');
  writeFileSync(bad, 'not a zip');
  assert.match(office('read', { path: bad }).out + office('sheet', { path: bad, edits: [{ cell: 'A1', value: 1 }] }).err, /damaged|not/);
});

test('CSV keeps its separator, line ends, and quotes', (t) => {
  const at = folder(t)('a.csv');
  writeFileSync(at, '\uFEFFname;note\r\nPen;"a;b"\r\n');
  must('sheet', { path: at, edits: [{ cell: 'A2', value: 'Ink' }], append_rows: [{ rows: [['Pad', 'say "hi"']] }] });
  assert.equal(readFileSync(at, 'utf8'), '\uFEFFname;note\r\nInk;"a;b"\r\nPad;"say ""hi"""\r\n');
  assert.match(must('read', { path: at }), /2\tInk\ta;b/);
});

test('sheet applies to the whole call, and nothing unknown is ignored', (t) => {
  const at = folder(t)('b.xlsx');
  must('sheet', { path: at, add_sheets: ['Books', 'Guide'], edits: [{ cell: 'A1', value: 'Title' }] });
  must('sheet', { path: at, sheet: 'Guide', edits: [{ cell: 'A1', value: 'Order' }, { sheet: 'Books', cell: 'B1', value: 'Author' }], append_rows: [{ rows: [['1']] }] });
  assert.deepEqual([values(at, 'Books').A1.v, values(at, 'Books').B1.v, values(at, 'Guide').A1.v], ['Title', 'Author', 'Order']);
  assert.ok(values(at, 'Guide').A2);
  const before = readFileSync(at);
  for (const args of [{ worksheet: 'Guide', edits: [{ cell: 'A1', value: 'x' }] }, { edits: [{ cell: 'A1', text: 'x' }] }, { sheet: 'Nope', edits: [{ cell: 'A1', value: 'x' }] }]) assert.equal(office('sheet', { path: at, ...args }).ok, false);
  assert.deepEqual(readFileSync(at), before);
});
