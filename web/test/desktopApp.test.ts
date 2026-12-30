import assert from 'node:assert/strict';
import { test } from 'node:test';
import { APP_DOWNLOADS, acceptsComputers, appSystem, chaskiPairUrl, reachableByApp, signInToken } from '../src/lib/desktopApp.ts';

test('the download matches the computer, and phones get none', () => {
  assert.equal(appSystem('Mozilla/5.0 (Windows NT 10.0; Win64; x64)'), 'windows');
  assert.equal(appSystem('Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7)'), 'mac');
  assert.equal(appSystem('Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7)', 5), null); // an iPad
  assert.equal(appSystem('Mozilla/5.0 (X11; Linux x86_64)'), 'linux');
  assert.equal(appSystem('Mozilla/5.0 (Linux; Android 15) Mobile'), null);
  assert.equal(appSystem('Mozilla/5.0 (iPhone; CPU iPhone OS 19_0 like Mac OS X)'), null);
  assert.deepEqual([...new Set(APP_DOWNLOADS.map((d) => d.system))], ['windows', 'mac', 'linux']);
});

test('the app is offered where it can connect', () => {
  assert.deepEqual(['app.mychaski.dev', 'mychaski.dev', 'notmychaski.dev', 'localhost'].map(acceptsComputers), [false, false, true, true]);
  assert.equal(reachableByApp('https:', 'chaski.example.com'), true);
  assert.equal(reachableByApp('http:', '192.168.1.4'), false);
  assert.equal(reachableByApp('http:', '127.0.0.1.example.com'), false);
  assert.equal(reachableByApp('http:', 'localhost'), true);
});

test('the token comes out of the address as it went in', () => {
  assert.equal(signInToken('#sign-in=a%2Bb+c%25%26d'), 'a+b c%&d'); // escaped by Go's url.QueryEscape
  assert.equal(signInToken('#sign-in='), '');
  assert.equal(signInToken('#/chat/sign-in=x'), '');
});

test('chaskiPairUrl encodes origin and pairing code safely', () => {
  assert.equal(
    chaskiPairUrl('https://chaski.example.com', 'ABCD-EFGH'),
    'chaski://pair?server=https%3A%2F%2Fchaski.example.com&code=ABCD-EFGH',
  );
});
