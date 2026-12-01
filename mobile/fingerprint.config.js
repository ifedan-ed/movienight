// What the runtime fingerprint leaves out (RELEASING.md, section 1, "The
// lasting fix"). eas.json, .gitignore and package.json's scripts never reach
// a phone, but Expo's defaults count them, so editing one after a build used
// to strand every installed phone until `npm run update:safe` put the
// build's copies back. Added with the builds that ask Movie Night's own
// update server (RELEASING.md, section 1b): a new runtime anyway, so leaving
// them out costs no installed build anything.
//
// The EAS project fields are left out too (owner, extra.eas and
// updates.url; ExpoConfigEASProject): none of them is native, and the
// release builds are made from the public copy (fastlane/Fastfile), which
// has none of them, while scripts/publish-update.sh computes the runtime
// in this checkout, which has them all. With them counted the two would
// never agree and no update would reach a fastlane build. The release lane
// checks that its build's runtime is the one this checkout computes.
//
// The channel is not counted: EAS Build and the fastlane phone lane both
// write the expo-channel-name header into the native config after the
// runtime is computed (and hand that runtime to the build with
// EXPO_UPDATES_FINGERPRINT_OVERRIDE), so one runtime serves every channel.
const { SourceSkips } = require('expo/fingerprint');

module.exports = {
  sourceSkips: SourceSkips.PackageJsonScriptsAll | SourceSkips.GitIgnore | SourceSkips.ExpoConfigEASProject,
  ignorePaths: ['eas.json'],
};
