import assert from 'node:assert/strict';
import { test } from 'node:test';
import { lastDocument, linkedPath, openerFor } from '../src/lib/documents.ts';
import { pluginDoc } from '../src/lib/pluginDoc.ts';
import type { PluginSummary, SessionEvent } from '../src/types.ts';

const office = { id: 'office', enabled: true, has_ui: true, opens: ['.pdf', '.xlsx'] } as PluginSummary;
const change = (seq: number, path: string) => ({ seq, kind: 'tool/result', payload: { change: { path } } }) as unknown as SessionEvent;

test('a file opens with the enabled plugin that names its extension', () => {
  assert.equal(openerFor([office], 'A Report.PDF')?.id, 'office');
  assert.equal(openerFor([office], 'pdf'), undefined);
  assert.equal(openerFor([office], 'a.docx'), undefined);
  assert.equal(openerFor([{ ...office, enabled: false }], 'a.pdf'), undefined);
});

test('only links to files count as paths', () => {
  assert.equal(linkedPath('out/My%20Budget.xlsx'), 'out/My Budget.xlsx');
  assert.equal(linkedPath('file:///tmp/a.pdf'), '/tmp/a.pdf');
  assert.equal(linkedPath('100%.pdf'), '100%.pdf');
  for (const href of ['https://example.com/a.pdf', '//example.com/a.pdf', 'javascript:alert(1)', 'mailto:a@b.c', '#top', undefined]) assert.equal(linkedPath(href), '');
});

test('the last document is the newest change that a plugin can show', () => {
  assert.deepEqual(lastDocument([change(1, '/w/a.pdf'), change(2, '/w/b.xlsx'), change(3, '/w/c.go')], [office]), { path: '/w/b.xlsx', seq: 2 });
  assert.equal(lastDocument([change(1, '/w/a.pdf')], []), null);
  const shown = { seq: 4, kind: 'tool/result', payload: { shown: '/w/d.pdf' } } as unknown as SessionEvent;
  assert.deepEqual(lastDocument([change(1, '/w/a.pdf'), shown], [office]), { path: '/w/d.pdf', seq: 4 });
});

test('a file name cannot break out of the page it is given to', () => {
  const doc = pluginDoc('<p>x</p>', 'f', 'dark', {} as never, [], '', { name: '</script><script>alert(1)//.pdf', path: '/a', version: '1' });
  assert.equal(doc.includes('</script><script>alert'), false);
});
