// Config plugin for the mpv player module, so `expo prebuild` sets up the
// native projects without hand edits.
//
// Android:
// - libmpv-android declares minSdk 26 while the app supports older phones.
//   overrideLibrary lets the app keep its own minimum; the app offers
//   "Play here" only on Android 8 (API 26) and later.
// - libmpv-android and React Native each ship libc++_shared.so; Gradle
//   refuses two copies unless told to keep one (pickFirsts), and which one
//   it keeps is not ours to choose. libmpv's is built with a newer NDK than
//   React Native's (r27): with React Native's copy, libmpv.so fails to load
//   (dlopen: cannot locate symbol std::__from_chars_floating_point, found on
//   the Android TV emulator on 2026-11-27: "libmpv did not start", a black
//   player on every Android device). So after the native libraries are
//   merged, libmpv's own copy replaces whichever was kept. The NDK's libc++
//   is backward compatible: the newest copy serves libraries built with
//   older NDKs too, which is the NDK's own rule for mixing prebuilt
//   libraries ("use the libc++_shared.so from the newest NDK").
//
// iOS needs nothing here: the pod fetches MPVKit's frameworks itself
// (ios/fetch_mpvkit.rb).
const { withAndroidManifest, withAppBuildGradle } = require("expo/config-plugins");

const MPV_PACKAGE = "dev.jdtech.mpv";
// The library the module depends on (android/build.gradle): keep the two the same.
const MPV_AAR = "dev.jdtech.mpv:libmpv:1.0.0@aar";
const PICK_FIRST = "pickFirsts += ['**/libc++_shared.so']";
const MARKER = "// mpv-player: one libc++_shared.so";
const CXX_MARKER = "// mpv-player: libmpv's libc++_shared.so";

// Gradle (Groovy) for app/build.gradle: after each variant's native
// libraries are merged, copy libmpv's libc++_shared.so over the one kept,
// for every ABI the app packages. The AAR is resolved by its coordinate,
// not looked for in Gradle's caches, so the copy can't pick up anything else.
const CXX_TASK = `${CXX_MARKER}
def mpvAar = configurations.detachedConfiguration(dependencies.create("${MPV_AAR}"))
tasks.configureEach { task ->
    if (!(task.name ==~ /merge.*NativeLibs/)) return
    task.doLast {
        def runtimes = zipTree(mpvAar.singleFile).matching { include "jni/*/libc++_shared.so" }.files
        task.outputs.files.files.each { out ->
            if (!out.isDirectory()) return
            out.eachFileRecurse { f ->
                if (f.name != "libc++_shared.so") return
                def abi = f.parentFile.name
                def mine = runtimes.find { it.parentFile.name == abi }
                if (mine != null) {
                    f.bytes = mine.bytes
                    logger.lifecycle("mpv-player: libc++_shared.so for \${abi} is libmpv's")
                }
            }
        }
    }
}
`;

function withMinSdkOverride(config) {
  return withAndroidManifest(config, (cfg) => {
    const manifest = cfg.modResults.manifest;
    manifest.$["xmlns:tools"] = manifest.$["xmlns:tools"] || "http://schemas.android.com/tools";
    const usesSdk = manifest["uses-sdk"]?.[0] ?? { $: {} };
    const libs = new Set((usesSdk.$["tools:overrideLibrary"] || "").split(",").map((s) => s.trim()).filter(Boolean));
    libs.add(MPV_PACKAGE);
    usesSdk.$["tools:overrideLibrary"] = [...libs].join(",");
    manifest["uses-sdk"] = [usesSdk];
    return cfg;
  });
}

function withOneCxxRuntime(config) {
  return withAppBuildGradle(config, (cfg) => {
    const gradle = cfg.modResults.contents;
    if (gradle.includes(MARKER)) return cfg;
    // A top-level android { } block of its own: Gradle merges it with the
    // template's, so this does not depend on the template's layout.
    cfg.modResults.contents = `${gradle}\n${MARKER}\nandroid {\n    packaging {\n        jniLibs {\n            ${PICK_FIRST}\n        }\n    }\n}\n`;
    return cfg;
  });
}

function withMpvCxxRuntime(config) {
  return withAppBuildGradle(config, (cfg) => {
    if (cfg.modResults.contents.includes(CXX_MARKER)) return cfg;
    cfg.modResults.contents = `${cfg.modResults.contents}\n${CXX_TASK}`;
    return cfg;
  });
}

module.exports = function withMpvPlayer(config) {
  config = withMinSdkOverride(config);
  config = withOneCxxRuntime(config);
  config = withMpvCxxRuntime(config);
  return config;
};

// For tests/mpv-plugin.test.cjs.
module.exports.MPV_AAR = MPV_AAR;
module.exports.CXX_TASK = CXX_TASK;
