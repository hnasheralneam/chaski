import assert from 'node:assert/strict';
import { mkdtemp, rm, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { test } from 'node:test';
import { buildDeckHtml, editDeckHtml, inlineLocalAssets, isDeckHtml, parseDeckHtml, readDeckHtml } from '../cli/deck-html.mjs';
import { THEME_NAMES, normalizeTheme, themeCss } from '../cli/deck-themes.mjs';

test('themes expose curated CSS tokens and reject unknown names', () => {
  for (const name of THEME_NAMES) {
    assert.equal(normalizeTheme(name), name);
    const css = themeCss(name);
    assert.match(css, /--bg:/);
    assert.match(css, /--accent:/);
    assert.match(css, /section\.slide/);
  }
  assert.throws(() => normalizeTheme('neon-unicorn'), /unknown theme/);
});

test('buildDeckHtml and parseDeckHtml round-trip slides, notes, metadata, and nested sections', () => {
  const html = buildDeckHtml({
    title: 'Launch Keynote',
    theme: 'editorial',
    css: '.custom-tag { color: red; }',
    script: 'window.__demo = 42;',
    slides: [
      { title: 'Cover', classes: 'hero', html: '<span class="eyebrow">Q4</span><h1>Launch Day</h1>', notes: 'Welcome everyone.' },
      { title: 'Nested', html: '<div class="grid-2"><section class="card"><h3>Left</h3></section><section class="card"><h3>Right</h3></section></div>', notes: 'Two columns.' },
    ],
  });
  assert.equal(isDeckHtml(html), true);
  const parsed = parseDeckHtml(html);
  assert.equal(parsed.title, 'Launch Keynote');
  assert.equal(parsed.theme, 'editorial');
  assert.equal(parsed.css, '.custom-tag { color: red; }');
  assert.equal(parsed.script, 'window.__demo = 42;');
  assert.equal(parsed.slides.length, 2);
  assert.equal(parsed.slides[0].notes, 'Welcome everyone.');
  assert.match(parsed.slides[1].html, /Right/);

  const summary = readDeckHtml(html);
  assert.match(summary, /# Launch Keynote \(theme: editorial, 2 slides\)/);
  assert.match(summary, /## Slide 1: Cover/);
  assert.match(summary, /\[Notes\] Welcome everyone\./);
});

test('editDeckHtml supports updating, inserting, deleting, and reordering slides', () => {
  const created = editDeckHtml(null, {
    title: 'Deck',
    theme: 'swiss',
    slides: [
      { title: 'One', html: '<h1>One</h1>', notes: 'n1' },
      { title: 'Two', html: '<h2>Two</h2>', notes: 'n2' },
      { title: 'Three', html: '<h2>Three</h2>', notes: 'n3' },
    ],
  });
  assert.equal(created.count, 3);

  const updated = editDeckHtml(created.html, {
    theme: 'dark-tech',
    slides: [{ number: 2, notes: 'updated note' }],
  });
  assert.equal(updated.theme, 'dark-tech');
  assert.equal(parseDeckHtml(updated.html).slides[1].notes, 'updated note');

  const inserted = editDeckHtml(updated.html, {
    at: 2,
    slides: [{ title: 'Inserted', html: '<h2>Inserted</h2>' }],
  });
  assert.equal(inserted.count, 4);
  assert.equal(parseDeckHtml(inserted.html).slides[1].title, 'Inserted');

  const deleted = editDeckHtml(inserted.html, { delete: '1,4' });
  assert.equal(deleted.count, 2);

  const reordered = editDeckHtml(deleted.html, { order: [2, 1] });
  const titles = parseDeckHtml(reordered.html).slides.map((s) => s.title);
  assert.deepEqual(titles, ['Two', 'Inserted']);
});

test('inlineLocalAssets inlines local SVG images and warns on external URLs', async () => {
  const dir = await mkdtemp(join(tmpdir(), 'chaski-deck-assets-'));
  try {
    await writeFile(join(dir, 'icon.svg'), '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 10 10"><circle cx="5" cy="5" r="4"/></svg>');
    const input = '<img src="icon.svg" alt="ok"><img src="https://example.com/pic.png" alt="ext">';
    const { html, warnings } = await inlineLocalAssets(input, dir);
    assert.match(html, /data:image\/svg\+xml;base64,/);
    assert.equal(warnings.length, 1);
    assert.match(warnings[0], /External image URL/);
  } finally {
    await rm(dir, { recursive: true, force: true });
  }
});
