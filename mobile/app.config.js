// Dynamic config on top of app.json, for one thing only: the Android TV build
// (EXPO_TV=1, eas.json profiles android-tv and android-tv-production) must
// *require* android.software.leanback. Google Play's Android TV track refuses a
// bundle whose manifest doesn't (versionCode 6 was refused for it).
//
// @react-native-tvos/config-tv writes the TV <uses-feature> tags (touchscreen
// and faketouch required="false", leanback) whenever EXPO_TV is on; its
// androidTVRequired option turns leanback's required="false" into "true".
// The option is added here, and only for the TV build, because the phone app
// and the iPhone app must stay exactly as they are: their resolved config is
// app.json untouched, so their runtime fingerprint doesn't move. This file
// itself is left out of the fingerprint (.fingerprintignore); what it changes
// is counted all the same, in the resolved config (`expoConfig`).
//
// tests/tv-manifest.test.cjs checks the merged manifest both ways.
const { boolish } = require('getenv');

const TV_PLUGIN = '@react-native-tvos/config-tv';

module.exports = ({ config }) => {
  // The native iPhone app's builds (eas.json ios-native*, MN_IOS_NATIVE=1)
  // share this project's credentials on EAS. With IOS_PUSH=true their
  // notifications need the Push Notifications capability in the bundle
  // id's provisioning profile, which EAS sets up from the entitlements it
  // reads here; the Expo app's builds (no MN_IOS_NATIVE) resolve exactly as
  // before. IOS_PUSH stays false until Push Notifications is on for the
  // App ID (ios/README.md, "Notifications on a device").
  if (boolish('MN_IOS_NATIVE', false) && boolish('IOS_PUSH', false)) {
    config = { ...config, ios: { ...config.ios, entitlements: { ...(config.ios?.entitlements ?? {}), 'aps-environment': 'production' } } };
  }
  // The same reading of EXPO_TV as config-tv's own ("1"/"true" on), so the
  // two can never disagree about whether this is the TV build.
  if (!boolish('EXPO_TV', false)) return config;

  let found = false;
  const plugins = (config.plugins ?? []).map((entry) => {
    const [name, props] = Array.isArray(entry) ? entry : [entry, undefined];
    if (name !== TV_PLUGIN) return entry;
    found = true;
    return [name, { ...props, androidTVRequired: true }];
  });
  // app.json lists config-tv; a TV build without it would be a phone app in
  // disguise, so say so rather than build it.
  if (!found) throw new Error(`app.config.js: ${TV_PLUGIN} is missing from app.json plugins`);
  return { ...config, plugins };
};
