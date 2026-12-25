import assert from 'node:assert/strict';
import { test } from 'node:test';
import { aliasFor, contextLabel, matchesQuery, modelChoices } from '../src/lib/models.ts';
import type { Endpoint, Settings } from '../src/lib/settings.ts';

const endpoint = (id: string, name: string): Endpoint => ({ id, name, base_url: '', provider: '', key_set: true });
const model = (endpoint: string, name: string) => ({ endpoint, model: name, context_window: 0, text_only: false });
const choices = (models: Settings['models'], default_alias = 'main') =>
  modelChoices({ models, default_alias } as Settings, [endpoint('', 'Main gateway'), endpoint('or', 'OpenRouter')]);

test('aliases of one model are offered once, the default first', () => {
  const c = choices({ fast: model('', 'big'), main: model('', 'big') });
  assert.deepEqual(c.models, ['main']);
  assert.deepEqual(c.hints, {});
});

test('the same model on two endpoints stays two choices', () => {
  const c = choices({ main: model('', 'big'), far: model('or', 'big'), solo: model('or', 'tiny') });
  assert.deepEqual(new Set(c.models), new Set(['main', 'far', 'solo']));
  assert.equal(c.labels.main, 'big · Main gateway');
  assert.equal(c.labels.far, 'big · OpenRouter');
  assert.equal(c.labels.solo, 'tiny');
  assert.deepEqual(c.hints, { solo: 'OpenRouter' });
});

test('search needs every word, in any order', () => {
  assert.ok(matchesQuery('', 'anything'));
  assert.ok(matchesQuery('router  GPT', 'openai/gpt-5', undefined, 'OpenRouter'));
  assert.ok(!matchesQuery('gpt groq', 'openai/gpt-5', 'OpenRouter'));
});

test('aliases fit the config file and stay free', () => {
  const taken = new Set(['big', 'or/big']);
  assert.equal(aliasFor('meta/llama:free', 'or', (a) => taken.has(a)), 'meta/llama-free');
  assert.equal(aliasFor('@cf/x', '', () => false), 'cf/x');
  assert.equal(aliasFor('big', 'ds', (a) => taken.has(a)), 'ds/big');
  assert.equal(aliasFor('big', 'or', (a) => taken.has(a)), 'or/big-2');
});

test('context sizes are short', () => {
  assert.deepEqual([512, 131072, 1048576, 1500000].map(contextLabel), ['512', '131K', '1M', '1.5M']);
});
