// Google Play's Android TV track takes only a bundle whose manifest requires
// android.software.leanback; the phone track must never get that requirement
// (it would hide the app from every phone). app.config.js turns it on for the
// TV build (EXPO_TV=1) alone. These tests resolve the real config the way
// `expo prebuild` and EAS do (`expo config --type introspect`, which runs the
// config plugins' AndroidManifest mods) and read the <uses-feature> tags, so a
// plugin update that drops the option shows up here, not as a refused upload.
const test = require('node:test');
const assert = require('node:assert/strict');
const { execFileSync } = require('node:child_process');
const path = require('node:path');

// The app folder: where app.json is (require.resolve is relative to this file).
const ROOT = path.dirname(require.resolve('../app.json'));
const EXPO = path.join(ROOT, 'node_modules', '.bin', 'expo');

// The resolved config for one build: EXPO_TV set as given, or taken out of the
// environment altogether for the phone build (one left in the shell must not
// decide the result).
function introspect(tv) {
  const env = { ...process.env };
  delete env.EXPO_TV;
  if (tv) env.EXPO_TV = '1';
  const out = execFileSync(EXPO, ['config', '--type', 'introspect', '--json'], { cwd: ROOT, env, encoding: 'utf8', stdio: ['ignore', 'pipe', 'ignore'] });
  return JSON.parse(out);
}

// <uses-feature> tags of the merged-to-be AndroidManifest, as { name: required }.
function features(config) {
  const tags = config._internal.modResults.android.manifest.manifest['uses-feature'] ?? [];
  return Object.fromEntries(tags.map((t) => [t.$['android:name'], t.$['android:required']]));
}

test('the TV build requires leanback and not a touchscreen', () => {
  const tv = introspect(true);
  const f = features(tv);
  assert.equal(f['android.software.leanback'], 'true', 'Play TV track: leanback required');
  assert.equal(f['android.hardware.touchscreen'], 'false', 'TVs have no touchscreen');
  assert.equal(f['android.hardware.faketouch'], 'false');
  assert.equal(tv.android.package, 'com.example.movienight', 'one Play listing, one package');
});

test('the phone build has no leanback requirement and stays app.json', () => {
  const phone = introspect(false);
  const f = features(phone);
  assert.equal(f['android.software.leanback'], undefined, 'phones: no TV feature tags at all');
  assert.equal(f['android.hardware.touchscreen'], undefined);
  // app.config.js returns app.json's plugins untouched here, so the phone and
  // iPhone runtime fingerprints (which count the resolved config) don't move.
  const appJson = require('../app.json').expo;
  assert.deepEqual(phone.plugins, appJson.plugins);
});
