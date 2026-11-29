// The Google Play build profiles in eas.json: the phone bundle (`production`)
// and the Android TV bundle (`android-tv-production`) must both be app bundles
// signed for the store, share the version code count, and the TV one must turn
// the TV config plugin on. A wrong profile only shows up after a paid build,
// so it is checked here.
const test = require('node:test');
const assert = require('node:assert/strict');
const eas = require('../eas.json');

// Resolve `extends` the way EAS does (one level is all this file uses).
function resolved(name) {
  const p = eas.build[name];
  assert.ok(p, `profile ${name} exists`);
  const base = p.extends ? resolved(p.extends) : {};
  return {
    ...base,
    ...p,
    env: { ...(base.env || {}), ...(p.env || {}) },
    android: { ...(base.android || {}), ...(p.android || {}) },
  };
}

test('production builds a store app bundle with its own version count', () => {
  const p = resolved('production');
  assert.equal(p.distribution, undefined, 'store distribution, not internal');
  assert.equal(p.android.buildType, undefined, 'EAS default: app-bundle (AAB)');
  assert.equal(p.autoIncrement, true);
  assert.equal(eas.cli.appVersionSource, 'remote');
});

test('android-tv-production is the TV app as a store bundle', () => {
  const p = resolved('android-tv-production');
  assert.equal(p.env.EXPO_TV, '1', 'turns @react-native-tvos/config-tv on');
  assert.equal(p.env.SENTRY_DISABLE_AUTO_UPLOAD, 'true');
  assert.equal(p.distribution, undefined, 'store distribution, not internal');
  assert.equal(p.android.buildType, undefined, 'an AAB, not the APK of android-tv');
  assert.equal(p.autoIncrement, true, 'next version code after the phone build');
  assert.equal(p.channel, 'android-tv', 'same update channel as the TV APK');
});

test('android-tv stays the side-loaded TV APK', () => {
  const p = resolved('android-tv');
  assert.equal(p.env.EXPO_TV, '1');
  assert.equal(p.android.buildType, 'apk');
  assert.equal(p.distribution, 'internal');
});

// scripts/safe-update.mjs publishes over-the-air updates per APP.targets
// entry; one that disagrees with eas.json would strand that build's devices
// (a wrong channel or EXPO_TV gives a runtime no build has).
test('every safe-update target is a profile here, with its channel and variables', async () => {
  const { APP } = await import('../scripts/safe-update.mjs');
  // The Google Play bundles and the APKs, phone and TV, all get updates.
  assert.deepEqual(APP.targets.filter((t) => t.platform === 'android').map((t) => t.profile).sort(), ['android-tv', 'android-tv-production', 'preview', 'production']);
  for (const t of APP.targets) {
    const p = resolved(t.profile);
    assert.equal(t.channel, p.channel, `${t.profile}: channel`);
    assert.equal(t.environment, p.distribution === 'internal' ? 'preview' : 'production', `${t.profile}: EAS environment (preview for internal builds, production for store ones)`);
    assert.equal(t.env.EXPO_TV, p.env.EXPO_TV, `${t.profile}: EXPO_TV`);
  }
});

test('android-tv-e2e is the TV app as a test APK, never a store build', () => {
  const p = resolved('android-tv-e2e');
  assert.equal(p.env.EXPO_TV, '1', 'the TV app');
  assert.equal(p.env.EXPO_PUBLIC_E2E, '1', 'with the test sign-in (store screenshots)');
  assert.equal(p.channel, 'e2e', 'updates only from the test channel');
  assert.equal(p.distribution, 'internal');
  assert.equal(p.withoutCredentials, true, 'not signed with the store key');
  assert.equal(p.android.buildType, 'apk');
});
