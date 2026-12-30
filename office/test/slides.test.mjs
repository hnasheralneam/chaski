import assert from 'node:assert/strict';
import { readFileSync, writeFileSync } from 'node:fs';
import { posix } from 'node:path';
import { test } from 'node:test';
import { strFromU8, strToU8, unzipSync, zipSync } from 'fflate';
import * as XLSX from 'xlsx';
import { folder, must, office } from './helpers.mjs';

const PNG = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==', 'base64');
const unzip = (path) => unzipSync(new Uint8Array(readFileSync(path)));

/** PowerPoint repairs or refuses a file in which a part, a type, or a relationship has nothing at its other end. */
function whole(path) {
  const parts = unzip(path), names = Object.keys(parts), used = new Set();
  for (const [, p] of strFromU8(parts['[Content_Types].xml']).matchAll(/PartName="\/([^"]+)"/g)) assert.ok(parts[p], `a type for the missing ${p}`);
  for (const rels of names.filter((n) => n.endsWith('.rels'))) {
    const dir = posix.dirname(posix.dirname(rels)), source = posix.join(dir, posix.basename(rels, '.rels')), ids = new Set();
    for (const [tag] of strFromU8(parts[rels]).matchAll(/<Relationship [^>]+>/g)) {
      ids.add(/ Id="([^"]+)"/.exec(tag)[1]);
      if (tag.includes('External')) continue;
      const target = / Target="([^"]+)"/.exec(tag)[1], at = target.startsWith('/') ? target.slice(1) : posix.join(dir, target);
      assert.ok(parts[at], `${rels} points at the missing ${at}`);
      used.add(at);
    }
    if (rels === '_rels/.rels') continue;
    assert.ok(parts[source], `${rels} belongs to nothing`);
    for (const [, id] of strFromU8(parts[source]).matchAll(/r:(?:id|embed)="([^"]+)"/g)) assert.ok(ids.has(id), `${source} names the missing ${id}`);
  }
  assert.deepEqual(names.filter((n) => !used.has(n) && !n.endsWith('.rels') && n !== '[Content_Types].xml'), [], 'parts that nothing uses');
  return parts;
}

function deck(at) {
  writeFileSync(at('dot.png'), PNG);
  return must('slides', { path: at('a.pptx'), slides: [
    { title: 'Year in review', subtitle: 'For the board', notes: 'Welcome.\nBegin slowly.' },
    { title: 'Visits & loans', text: '- Up **12%**\n  - Mostly <students>\n- [Source](https://example.org)', chart: { type: 'column', categories: ['Q1', 'Q2'], series: [{ name: 'Visits', values: [10, null] }] } },
    { title: 'Costs', table: [['Item', 'Cost'], ['Van', 45000]] },
    { title: 'The room', image: at('dot.png'), image_alt: 'A dot' },
  ] });
}

test('Slides: create a deck and read it back', (t) => {
  const at = folder(t);
  assert.match(deck(at), /\+Slide 1: Year in review\n[^]*a\.pptx has 4 slides\./);
  const parts = whole(at('a.pptx')), text = must('read', { path: at('a.pptx') });
  assert.match(text, /## Slide 1\n# Year in review\nFor the board\n\[Notes\] Welcome\.\nBegin slowly\./);
  assert.match(text, /# Visits & loans\nUp 12%\n {2}Mostly <students>\nSource\n\[Chart: bar\]\nVisits: Q1 = 10; Q2 = \n/);
  assert.match(text, /\| Item \| Cost \|\n\| Van \| 45000 \|/);
  assert.match(text, /\[Picture: A dot\]/);
  const book = XLSX.read(parts['ppt/embeddings/Microsoft_Excel_Sheet1.xlsx']);
  assert.equal(book.Sheets.Sheet1.B2.v, 10, 'the data of a chart can be edited');
});

test('Slides: add, rewrite, delete, and reorder', (t) => {
  const at = folder(t), path = at('a.pptx');
  deck(at);
  const titles = () => [...must('read', { path }).matchAll(/^# (.*)$/gm)].map((m) => m[1]);
  must('slides', { path, at: 2, slides: [{ title: 'Added' }, { number: 3, title: 'Costs, again', text: 'Less' }], delete: '2,4' });
  assert.deepEqual(titles(), ['Year in review', 'Added', 'Costs, again']);
  const parts = whole(path);
  assert.ok(!Object.keys(parts).some((p) => /chart|media|embeddings/.test(p)), 'what only deleted slides used is gone');
  must('slides', { path, order: [3, 1, 2] });
  assert.deepEqual(titles(), ['Costs, again', 'Year in review', 'Added']);
  must('slides', { path, slides: [{ number: 1, notes: 'New words' }, { number: 2, title: 'Rewritten' }], replace: [{ find: 'Added', replace: 'Changed' }] });
  assert.deepEqual(titles(), ['Costs, again', 'Rewritten', 'Changed']);
  assert.match(must('read', { path }), /Less\n\[Notes\] New words[^]*# Rewritten\n\[Notes\] Welcome/, 'notes stay when a slide is written anew');
  whole(path);
});

test('Slides: a deck with sections and links between slides stays whole', (t) => {
  const at = folder(t), path = at('a.pptx');
  deck(at);
  const parts = unzip(path), edit = (p, f) => { parts[p] = strToU8(f(strFromU8(parts[p]))); };
  const ids = [...strFromU8(parts['ppt/presentation.xml']).matchAll(/<p:sldId id="(\d+)"/g)].map((m) => m[1]);
  edit('ppt/presentation.xml', (x) => x.replace('</p:presentation>', `<p:extLst><p:ext uri="{521415D9-36F7-43E2-AB2F-B90AF26B5E84}"><p14:sectionLst xmlns:p14="http://schemas.microsoft.com/office/powerpoint/2010/main"><p14:section name="All" id="{00000000-0000-0000-0000-000000000001}"><p14:sldIdLst>${ids.map((i) => `<p14:sldId id="${i}"/>`).join('')}</p14:sldIdLst></p14:section></p14:sectionLst></p:ext></p:extLst></p:presentation>`));
  edit('ppt/slides/_rels/slide1.xml.rels', (x) => x.replace('</Relationships>', '<Relationship Id="rId99" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/slide" Target="slide2.xml"/></Relationships>'));
  edit('ppt/slides/slide1.xml', (x) => x.replace(/(<p:cNvPr id="2"[^>]*)\/>/, '$1><a:hlinkClick r:id="rId99" action="ppaction://hlinksldjump"/></p:cNvPr>'));
  writeFileSync(path, zipSync(parts));
  assert.equal(must('read', { path }).match(/^## Slide/gm).length, 4, 'sections do not count slides twice');
  must('slides', { path, delete: '2', slides: [{ title: 'Last' }] });
  const after = whole(path), pres = strFromU8(after['ppt/presentation.xml']);
  assert.ok(!strFromU8(after['ppt/slides/slide1.xml']).includes('hlinkClick'));
  const listed = (tag) => [...pres.matchAll(new RegExp(`<${tag}:sldId id="(\\d+)"`, 'g'))].map((m) => m[1]);
  assert.deepEqual(listed('p14'), listed('p'));
});

test('Slides: colors keep text readable, and too much text is reported', (t) => {
  const at = folder(t), path = at('a.pptx');
  deck(at);
  must('slides', { path, accent: '#FFE14D', style: 'dark' });
  const parts = whole(path);
  assert.match(strFromU8(parts['ppt/theme/theme1.xml']), /<a:accent1><a:srgbClr val="FFE14D"\/>/);
  assert.match(strFromU8(parts['ppt/slideLayouts/slideLayout1.xml']), /val="dk1"/);
  assert.match(strFromU8(parts['ppt/slides/slide3.xml']), /val="dk1"/);
  assert.match(must('slides', { path, slides: [{ title: 'Long', text: '- many words\n'.repeat(60) }] }), /New slide 5: there is too much text/);
});

test('Slides: requests that cannot be met change nothing', (t) => {
  const at = folder(t), path = at('a.pptx');
  deck(at);
  const before = readFileSync(path);
  for (const [args, message] of [
    [{ slides: [{ title: 'x', body: 'y' }] }, /no "body"/],
    [{ slides: [{ number: 9, title: 'x' }] }, /9 is not a slide of this presentation, which has 4/],
    [{ slides: [{ title: 'x', image: at('a.pptx') }] }, /PNG, JPEG, or GIF/],
    [{ slides: [{ title: 'x', chart: { type: 'pie', categories: ['a'], series: [{ values: [1, 2] }] } }] }, /2 values for 1 categories/],
    [{ slides: [{ title: 'x', text: 'a', right: 'b', table: [['c']] }] }, /room for two/],
    [{ replace: [{ find: 'Costs', replace: 'x' }, { find: 'absent', replace: 'x' }] }, /"absent" is not in the presentation/],
    [{ delete: '1-4' }, /at least one slide/],
    [{ order: [1, 2] }, /each of the 4 slides once/],
    [{}, /nothing to do/],
  ]) assert.match(office('slides', { path, ...args }).err, message);
  assert.ok(before.equals(readFileSync(path)));
  assert.match(office('slides', { path: at('b.pptx'), delete: '1' }).err, /needs slides/);
});
