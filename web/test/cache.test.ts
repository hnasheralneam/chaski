import assert from 'node:assert/strict';
import test from 'node:test';
import { LruCache } from '../src/lib/cache.ts';

test('LruCache evicts the least recently used entry', () => {
  const cache = new LruCache<string, number>(2);
  cache.set('a', 1);
  cache.set('b', 2);
  assert.equal(cache.get('a'), 1); // refreshes 'a'
  cache.set('c', 3); // evicts 'b'
  assert.equal(cache.get('b'), undefined);
  assert.equal(cache.get('a'), 1);
  assert.equal(cache.get('c'), 3);
  assert.equal(cache.size, 2);
});

test('LruCache delete and clear remove entries', () => {
  const cache = new LruCache<string, string>(3);
  cache.set('x', 'hello');
  cache.set('y', 'world');
  cache.delete('x');
  assert.equal(cache.has('x'), false);
  assert.equal(cache.get('y'), 'world');
  cache.clear();
  assert.equal(cache.size, 0);
});
