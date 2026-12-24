import assert from 'node:assert/strict';
import { test } from 'node:test';
import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import ReactMarkdown from 'react-markdown';
import remarkGfm from 'remark-gfm';
import { markdownBlocks } from '../src/lib/markdownBlocks.ts';

const html = (text: string) => renderToStaticMarkup(createElement(ReactMarkdown, { remarkPlugins: [remarkGfm] }, text)).replace(/<link rel="preload"[^>]*>/g, '').replace(/>\s+</g, '><');

const parts = [
  '# Title', 'plain text\nsecond line', '- a\n- b', '- loose\n\n- list\n\n  inside it', '1. one\n2. two\n\n3. three', '```js\nconst a = 1;\n\n# not a title\n\nb()\n```', '~~~\n```\n\nx\n~~~',
  '> quote', '> quote\n\n> another', '| a | b |\n|---|---|\n| 1 | 2 |', '**bold** start', '---', '    indented code', 'Setext\n===', '[link](https://x.y)', '![pic](a.png)', '`` ` `` tick', '1986\\. A year', '* * *', '```unclosed\n\ntext',
  '- item\n\n      code in item', '~~gone~~ text', '<b>html</b>',
];

test('pieces render the same as the whole, however long the text has grown', () => {
  let seed = 7;
  const random = (n: number) => (seed = (seed * 48271) % 2147483647) % n;
  for (let round = 0; round < 150; round++) {
    const text = Array.from({ length: 2 + random(6) }, () => parts[random(parts.length)]).join(random(4) ? '\n\n' : '\n');
    for (const cut of [text.length, 1 + random(text.length)]) {
      const now = text.slice(0, cut);
      const blocks = markdownBlocks(now);
      assert.equal(blocks.join(''), now);
      assert.equal(blocks.map(html).join(''), html(now), JSON.stringify(now));
    }
  }
});

test('long answers are cut, and text that refers elsewhere is not', () => {
  assert.equal(markdownBlocks('one\n\ntwo\n\n## three\n\nfour').length, 4);
  assert.equal(markdownBlocks('see [a]\n\nmore\n\n[a]: https://x.y').length, 1);
  assert.equal(markdownBlocks('note[^1]\n\nmore\n\n[^1]: text').length, 1);
});
