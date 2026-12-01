// The build profiles left in eas.json. Store and sideload builds are made
// with fastlane on GitHub's runners (RELEASING.md, "Release builds"), and
// over-the-air updates come from Movie Night's own server, so EAS keeps only
// the test builds its Maestro walk-throughs run on (.eas/workflows). Each
// must stay a test build: never signed with the store key, never on a
// release update channel. A store profile added back here would be a build
// outside the release path, so it fails this test.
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

test('only test profiles are left, and nothing is submitted from EAS', () => {
  assert.deepEqual(Object.keys(eas.build).sort(), ['android-tv-e2e', 'e2e', 'ios-native-sim', 'tv-native', 'tv-native-e2e']);
  assert.equal(eas.submit, undefined, 'store uploads go through fastlane');
});

test('every profile is an unsigned internal build off the release channels', () => {
  for (const name of Object.keys(eas.build)) {
    const p = resolved(name);
    assert.equal(p.distribution, 'internal', `${name}: internal`);
    assert.equal(p.withoutCredentials, true, `${name}: not signed with the store key`);
    assert.ok(p.channel === undefined || p.channel === 'e2e', `${name}: updates only from the test channel`);
    assert.notEqual(p.autoIncrement, true, `${name}: moves no store build number`);
  }
});

test('android-tv-e2e is the old Expo TV app as a test APK', () => {
  const p = resolved('android-tv-e2e');
  assert.equal(p.env.EXPO_TV, '1', 'the TV app');
  assert.equal(p.env.EXPO_PUBLIC_E2E, '1', 'with the test sign-in (store screenshots)');
  assert.equal(p.android.buildType, 'apk');
});
