import assert from 'node:assert/strict';
import { test } from 'node:test';
import { completions, parseCommand } from '../src/lib/commands.ts';

test('slash commands', () => {
  assert.deepEqual(parseCommand('/goal  fix the\ntests '), { name: 'goal', rest: 'fix the\ntests' });
  assert.deepEqual(parseCommand('/goal'), { name: 'goal', rest: '' });
  for (const text of ['/goals x', '/usr/bin is full', 'set a /goal', 'toString', '/']) assert.equal(parseCommand(text), null);
  assert.deepEqual(completions('/').map((c) => c.name), ['btw', 'goal']);
  assert.deepEqual(completions('/go').map((c) => c.name), ['goal']);
  assert.equal(completions('/goal ').length, 0);
});
