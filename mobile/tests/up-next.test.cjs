// What an Up next card on Home offers (src/lib/upNext.ts): Play for an
// episode in a library; for a next episode nobody has, Request for its
// season or how far Sonarr is with it, as on the website.
const { test } = require('node:test');
const assert = require('node:assert/strict');

let mod;
const load = async () => (mod ??= await import('../src/lib/upNext.ts'));

const NOW = Date.parse('2026-11-23T12:00:00Z');
const waiting = (over) => ({ playable: false, key: 'tv:1399', season: 3, request: null, ...over });

test('an episode in a library keeps its Play', async () => {
  const { upNextAction } = await load();
  assert.deepEqual(upNextAction({ playable: true, key: 'tv:1399', season: 3 }), { kind: 'play' });
  // Older servers leave playable out: a card plays, as before.
  assert.deepEqual(upNextAction({ key: 'tv:1399', season: 3 }), { kind: 'play' });
});

test('a card the server cannot name a season for keeps its Play (as the website)', async () => {
  const { upNextAction } = await load();
  assert.deepEqual(upNextAction(waiting({ season: null })), { kind: 'play' });
  assert.deepEqual(upNextAction(waiting({ key: null })), { kind: 'play' });
});

test('nobody has it: Request for that season only', async () => {
  const { upNextAction } = await load();
  assert.deepEqual(upNextAction(waiting()), { kind: 'request', season: 3 });
});

test('requested, downloading, available', async () => {
  const { upNextAction } = await load();
  assert.deepEqual(upNextAction(waiting({ request: 'pending' })), { kind: 'status', icon: 'clock', label: 'Requested' });
  // Sonarr hasn't found a release yet: no download to show.
  assert.deepEqual(upNextAction(waiting({ request: 'processing' })), { kind: 'status', icon: 'clock', label: 'Requested' });
  const eta = new Date(NOW + 20 * 60 * 1000).toISOString();
  assert.deepEqual(upNextAction(waiting({ request: 'processing', download: { percent: 42, eta } }), { now: NOW }),
    { kind: 'status', icon: 'download', label: '42% · 20 min', spoken: 'Downloading 42% · 20 min left', percent: 42 });
  assert.deepEqual(upNextAction(waiting({ request: 'processing', download: { percent: 7 } })),
    { kind: 'status', icon: 'download', label: '7%', spoken: 'Downloading 7%', percent: 7 });
  assert.deepEqual(upNextAction(waiting({ request: 'available' })), { kind: 'status', icon: 'check', label: 'Available' });
});

test("the request's answer stands over the card the server sent", async () => {
  const { upNextAction } = await load();
  assert.deepEqual(upNextAction(waiting(), { live: { request: 'pending' } }), { kind: 'status', icon: 'clock', label: 'Requested' });
  assert.deepEqual(upNextAction(waiting(), { live: { request: 'approval' } }), { kind: 'status', icon: 'clock', label: 'Asked a grown-up' });
  assert.deepEqual(upNextAction(waiting(), { live: { request: 'dry_run' } }), { kind: 'status', icon: 'info', label: 'Test mode: request not sent' });
  // A show in the library for its other seasons is still no Play here.
  assert.deepEqual(upNextAction(waiting(), { live: { request: null } }), { kind: 'request', season: 3 });
});

test("a kid's profile asks only when its requests wait for a grown-up", async () => {
  const { upNextAction } = await load();
  assert.deepEqual(upNextAction(waiting(), { profile: { kid: true, requests: 'off' } }), { kind: 'status', icon: 'info', label: 'Not in the library' });
  assert.deepEqual(upNextAction(waiting(), { profile: { kid: true, requests: 'approval' } }), { kind: 'request', season: 3 });
  assert.deepEqual(upNextAction(waiting(), { profile: { kid: false, requests: 'off' } }), { kind: 'request', season: 3 });
  // Its request already made shows as made, whatever the profile.
  assert.deepEqual(upNextAction(waiting({ request: 'pending' }), { profile: { kid: true, requests: 'off' } }), { kind: 'status', icon: 'clock', label: 'Requested' });
});

test('until: the time left in words', async () => {
  const { until } = await load();
  assert.equal(until(null, NOW), '');
  assert.equal(until(new Date(NOW + 30 * 1000).toISOString(), NOW), 'almost done');
  assert.equal(until(new Date(NOW + 3 * 3600 * 1000).toISOString(), NOW), '3 h left');
  assert.equal(until(new Date(NOW + 2 * 86400 * 1000).toISOString(), NOW), '2 d left');
});
