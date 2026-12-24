import assert from 'node:assert/strict';
import { test } from 'node:test';
import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import ReactMarkdown from 'react-markdown';
import remarkGfm from 'remark-gfm';
import { lineBreaks } from '../src/lib/lineBreaks.ts';
import { groupSessions, recentProjects } from '../src/lib/projects.ts';
import { waitingLabel } from '../src/lib/waiting.ts';
import type { Session } from '../src/types.ts';

const session = (id: string, workspace_path: string, updated_at: string, pinned_at?: string) => ({ id, workspace_path, updated_at, pinned_at }) as Session;
const list = [
  session('a', '/w/app', '2026-12-24T12:00:00Z'),
  session('b', '/w/site', '2026-12-23T12:00:00Z', '2026-12-23T13:00:00Z'),
  session('c', '/w/app', '2026-12-01T12:00:00Z'),
  session('d', '/x/app', '2026-11-01T12:00:00Z'),
];

test('sessions group by day or project, pinned ones first', () => {
  const ids = (by: 'day' | 'project') => groupSessions(list, by, new Date('2026-12-24T18:00:00Z')).map((g) => `${g.label}:${g.items.map((s) => s.id).join('')}`);
  assert.deepEqual(ids('day'), ['Pinned:b', 'Today:a', 'Older:cd']);
  assert.deepEqual(ids('project'), ['Pinned:b', 'app:ac', 'app:d']);
  assert.deepEqual(recentProjects(list).map((p) => `${p.path} ${p.sessions}`), ['/w/app 2', '/w/site 1', '/x/app 1']);
});

test('the waiting label says what the model is doing', () => {
  const s = { text: '', thinking: '' };
  assert.equal(waitingLabel(s, 1000, 114_000), 'Thinking…');
  assert.equal(waitingLabel(s, 5000, 114_000), 'Reading 114k tokens…');
  assert.equal(waitingLabel(s, 5000, 0), 'Waiting for the model…');
  assert.equal(waitingLabel({ ...s, thinking: 'hm' }, 5000, 114_000), 'Thinking…');
  assert.equal(waitingLabel({ ...s, writing: { tool: 'write', bytes: 4300 } }, 5000, 114_000), 'Writing a file… 4.2 KB');
  assert.equal(waitingLabel({ ...s, retry: 'The model is busy.' }, 5000, 0), 'The model is busy. Trying again…');
});

test('a <br> in a table cell breaks the line, and other HTML stays text', () => {
  const html = renderToStaticMarkup(createElement(ReactMarkdown, { remarkPlugins: [remarkGfm, lineBreaks] }, '| a | b |\n|:-:|--:|\n| one<br>two | <b>x</b> `p \\| q` |'));
  assert.match(html, /one<br\/>\s*two/);
  assert.match(html, /&lt;b&gt;x&lt;\/b&gt;/);
  assert.match(html, /<code>p \| q<\/code>/);
  assert.match(html, /text-align:center/);
});
