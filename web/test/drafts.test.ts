import assert from 'node:assert/strict';
import { test } from 'node:test';
import { clearDraft, NEW_SESSION, readDraft, writeDraft } from '../src/lib/drafts.ts';

const store = new Map<string, string>();
(globalThis as { localStorage?: unknown }).localStorage = {
  getItem: (k: string) => store.get(k) ?? null,
  setItem: (k: string, v: string) => { store.set(k, v); },
  removeItem: (k: string) => { store.delete(k); },
};

const wait = (ms: number) => new Promise((resolve) => setTimeout(resolve, ms));

test('a draft reaches storage after the typing stops, not on every change', async () => {
  writeDraft(NEW_SESSION, { text: 'h', files: [] });
  writeDraft(NEW_SESSION, { text: 'hi', files: [] });
  assert.equal(readDraft(NEW_SESSION).text, 'hi');
  assert.equal(store.get('chaski-draft:new'), undefined, 'storage was written during typing');
  await wait(400);
  assert.equal(store.get('chaski-draft:new'), JSON.stringify({ text: 'hi', files: [] }));
  clearDraft(NEW_SESSION);
  await wait(400);
  assert.equal(store.get('chaski-draft:new'), undefined, 'a cleared draft stayed in storage');
});
