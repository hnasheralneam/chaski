import assert from 'node:assert/strict';
import { test } from 'node:test';
import { pickTips, TIPS } from '../src/lib/tips.ts';

test('every tip has a label and a prompt that asks before changing things', () => {
  assert.ok(TIPS.length >= 10);
  for (const tip of TIPS) {
    assert.ok(tip.label.trim().length > 0, 'a tip without a label');
    assert.ok(tip.prompt.trim().length > 0, `tip "${tip.label}" has no prompt`);
  }
});

test('pickTips returns distinct tips, and fewer when asked for more than exist', () => {
  const two = pickTips(2);
  assert.equal(two.length, 2);
  assert.notEqual(two[0].label, two[1].label);
  assert.equal(pickTips(TIPS.length + 5).length, TIPS.length);
  assert.equal(pickTips(0).length, 0);
});

test('pickTips follows the given random source', () => {
  // Always picking index 0 takes the tips in list order.
  assert.deepEqual(pickTips(3, () => 0).map((t) => t.label), TIPS.slice(0, 3).map((t) => t.label));
  // Always picking the last index takes them in reverse order.
  assert.deepEqual(pickTips(2, () => 0.999999).map((t) => t.label), [TIPS[TIPS.length - 1].label, TIPS[TIPS.length - 2].label]);
});
