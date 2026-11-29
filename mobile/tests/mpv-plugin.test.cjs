// The mpv player's config plugin (modules/mpv-player/app.plugin.js) puts
// libmpv's own libc++_shared.so into the app, over React Native's older one
// that left libmpv unable to load (a black player on Android, 2026-11-27).
// These tests keep the plugin's copy of the library's coordinate the same as
// the module's dependency, so updating one without the other can't bring
// the old runtime back unnoticed.
const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');

const plugin = require('../modules/mpv-player/app.plugin.js');
const gradle = fs.readFileSync(path.join(__dirname, '../modules/mpv-player/android/build.gradle'), 'utf8');

test('the plugin copies the runtime from the libmpv the module depends on', () => {
  const dep = gradle.match(/implementation '(dev\.jdtech\.mpv:libmpv:[^']+)'/);
  assert.ok(dep, 'android/build.gradle depends on libmpv');
  assert.equal(plugin.MPV_AAR, `${dep[1]}@aar`);
});

test('the Gradle step replaces libc++_shared.so after every merge of native libraries', () => {
  assert.match(plugin.CXX_TASK, /merge\.\*NativeLibs/);
  assert.match(plugin.CXX_TASK, /jni\/\*\/libc\+\+_shared\.so/);
  // Groovy interpolates ${abi} itself: the JavaScript must leave it as text.
  assert.match(plugin.CXX_TASK, /\$\{abi\}/);
});
