import { describe, it } from 'node:test';
import assert from 'node:assert/strict';
import { isChunkLoadError, reloadForNewBuild } from '../src/lib/chunkReload.ts';

function memoryStorage() {
  const map = new Map<string, string>();
  return {
    getItem: (k: string) => map.get(k) ?? null,
    setItem: (k: string, v: string) => {
      map.set(k, v);
    },
  };
}

describe('isChunkLoadError', () => {
  it('matches browser and Vite dynamic import failures', () => {
    assert.equal(isChunkLoadError(new TypeError('error loading dynamically imported module: http://10.0.0.75:18080/assets/ConfigView-BQykbwqg.js')), true);
    assert.equal(isChunkLoadError(new TypeError('Failed to fetch dynamically imported module: /assets/SettingsView.js')), true);
    assert.equal(isChunkLoadError(new Error('Importing a module script failed.')), true);
    assert.equal(isChunkLoadError(new Error('Unable to preload CSS for /assets/foo.css')), true);
  });

  it('ignores unrelated errors', () => {
    assert.equal(isChunkLoadError(new Error('Network request failed')), false);
    assert.equal(isChunkLoadError(new TypeError('Cannot read properties of undefined')), false);
    assert.equal(isChunkLoadError(null), false);
  });
});

describe('reloadForNewBuild', () => {
  it('reloads once and suppresses repeats inside the cooldown window', () => {
    const storage = memoryStorage();
    let reloads = 0;
    const reload = () => {
      reloads++;
    };

    assert.equal(reloadForNewBuild(storage, reload, 100_000), true);
    assert.equal(reloads, 1);

    assert.equal(reloadForNewBuild(storage, reload, 105_000), false);
    assert.equal(reloads, 1);

    assert.equal(reloadForNewBuild(storage, reload, 120_000), true);
    assert.equal(reloads, 2);
  });
});
