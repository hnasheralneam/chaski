import assert from 'node:assert/strict';
import { test } from 'node:test';
import { duration, clockTime, plural } from '../src/lib/format.ts';

test('a running clock shows whole seconds', () => {
  assert.deepEqual([-50, 0, 3999, 60_000, 72_500, 3_725_000].map(clockTime), ['0s', '0s', '3s', '1m 0s', '1m 12s', '1h 2m']);
  assert.deepEqual([0, 1, 2].map((n) => plural(n, 'turn')), ['0 turns', '1 turn', '2 turns']);
});

test('long durations use hours and days', () => {
  assert.equal(duration(65_000), '1m 5s');
  assert.equal(duration(3_599_999), '1h 0m');
  assert.equal(duration(365 * 60_000), '6h 5m');
  assert.equal(duration(50 * 3_600_000), '2d 2h');
});
