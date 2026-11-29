// What Play does (src/lib/playChoice.ts): every title that plays opens the
// app's own player, or the website's on a device without one.
const { test } = require('node:test');
const assert = require('node:assert/strict');

let mod;
const load = async () => (mod ??= await import('../src/lib/playChoice.ts'));

const phone = { playHere: true };
const old = { playHere: false }; // Android 7, the web build

test('not in any library', async () => {
  const { playChoice } = await load();
  assert.deepEqual(playChoice({ available: false }, phone), { kind: 'missing' });
  assert.deepEqual(playChoice({ available: false }, old), { kind: 'missing' });
});

test("a title that plays opens the app's player, Jellyfin's copy as well as the library's", async () => {
  const { playChoice } = await load();
  assert.deepEqual(playChoice({ available: true }, phone), { kind: 'here' });
  assert.deepEqual(playChoice({ available: true, in_library: false }, phone), { kind: 'here' });
  assert.deepEqual(playChoice({ available: true }, old), { kind: 'website' });
});

test('watch paths name the episode only when both parts are known', async () => {
  const { watchPath } = await load();
  assert.equal(watchPath('movie', 603), '/watch/movie/603');
  assert.equal(watchPath('tv', 1399, 1, 2), '/watch/tv/1399?season=1&episode=2');
  assert.equal(watchPath('tv', 1399, 1, null), '/watch/tv/1399');
});
