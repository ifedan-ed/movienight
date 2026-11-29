// What a season page offers to request (src/lib/seasonRequests.ts): each
// episode nobody has gets Request, or how far its request is; the season
// gets Request while any episode is left to ask for, as on the website.
const { test } = require('node:test');
const assert = require('node:assert/strict');

let mod;
const load = async () => (mod ??= await import('../src/lib/seasonRequests.ts'));
const ep = (over) => ({ in_library: false, request: null, ...over });

test('an episode nobody has can be requested; one in a library offers nothing', async () => {
  const { episodeAction } = await load();
  assert.deepEqual(episodeAction(ep(), true), { kind: 'request' });
  assert.deepEqual(episodeAction(ep({ in_library: true }), true), { kind: 'none' });
});

test('an asked episode says how far it is', async () => {
  const { episodeAction } = await load();
  assert.deepEqual(episodeAction(ep({ request: 'pending' }), true), { kind: 'status', icon: 'clock', label: 'Requested' });
  assert.deepEqual(episodeAction(ep({ request: 'processing' }), true), { kind: 'status', icon: 'download', label: 'Downloading' });
  assert.deepEqual(episodeAction(ep({ request: 'available' }), true), { kind: 'status', icon: 'check', label: 'Available' });
  assert.deepEqual(episodeAction(ep({ request: 'approval' }), true), { kind: 'status', icon: 'clock', label: 'Asked a grown-up' });
});

test('no Sonarr, or a kid whose requests are off: nothing is offered', async () => {
  const { episodeAction, seasonAction } = await load();
  assert.deepEqual(episodeAction(ep(), false), { kind: 'none' });
  assert.deepEqual(seasonAction([ep()], false), { kind: 'none' });
});

test('the season: Request while an episode is left, else how far they are', async () => {
  const { seasonAction } = await load();
  // One episode asked, the rest not: the season can still be asked for.
  assert.deepEqual(seasonAction([ep({ request: 'pending' }), ep()], true), { kind: 'request' });
  assert.deepEqual(seasonAction([ep({ request: 'pending' }), ep({ in_library: true })], true), { kind: 'status', icon: 'clock', label: 'Requested' });
  assert.deepEqual(seasonAction([ep({ request: 'pending' }), ep({ request: 'processing' })], true), { kind: 'status', icon: 'clock', label: 'Downloading' });
  assert.deepEqual(seasonAction([ep({ request: 'approval' }), ep({ request: 'approval' })], true), { kind: 'status', icon: 'clock', label: 'Asked a grown-up' });
  // Everything here, or available: nothing to say.
  assert.deepEqual(seasonAction([ep({ in_library: true })], true), { kind: 'none' });
  assert.deepEqual(seasonAction([ep({ request: 'available' }), ep({ in_library: true })], true), { kind: 'none' });
  assert.deepEqual(seasonAction([], true), { kind: 'none' });
});
