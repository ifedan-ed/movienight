#!/usr/bin/env node
// Turns this folder (mobile/ of the public copy) into the phone app as it
// asks the install's own update server, the way the private repository's
// mobile/app.json has it:
//
//   node release/overlay.mjs --app-id com.example.app --host movies.example.org --certificate cert.pem
//
//   - app.json: the app id over com.example.movienight (android.package,
//     ios.bundleIdentifier: exactly 2) and the host over
//     movienight.example.com (the webcredentials domain: exactly 1); any
//     other count stops it, so a moved setting is a failed release;
//   - app.json gets the update settings the public copy leaves out:
//     updates.url, codeSigningCertificate and codeSigningMetadata;
//   - the certificate goes to certs/updates-certificate.crt.
// The runtime settings (fingerprint.config.js) are the same file in both
// copies, so nothing else is needed for the runtimes to agree.
//
// One implementation for both users: the fastlane phone lane
// (fastlane/Fastfile) runs it before computing the runtime, and the
// maintainer's scripts/check-release-runtime.sh runs it on a fresh export to
// prove the runtime equals the private branch's. Only Node's own modules.
import { existsSync, mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { parseArgs } from "node:util";

const here = dirname(dirname(fileURLToPath(import.meta.url))); // mobile/
const { values: o } = parseArgs({
  options: { "app-id": { type: "string" }, host: { type: "string" }, certificate: { type: "string" } },
});
for (const k of ["app-id", "host", "certificate"]) {
  if (!o[k]) {
    console.error(`--${k} is required`);
    process.exit(2);
  }
}
// The same three values as the private app.json; a drift shows as
// a runtime mismatch in the lane and in check-release-runtime.sh.
const CERT = "./certs/updates-certificate.crt";
const KEY_ID = "main";
const ALG = "rsa-v1_5-sha256";

const appPath = join(here, "app.json");
let text = readFileSync(appPath, "utf8");
const swap = (from, to, count) => {
  const found = text.split(from).length - 1;
  if (found !== count) throw new Error(`app.json: ${found} times ${from}, expected ${count}`);
  text = text.split(from).join(to);
};
swap("com.example.movienight", o["app-id"], 2);
swap("movienight.example.com", o.host, 1);
const config = JSON.parse(text);
if (config.expo.updates) throw new Error("app.json already has updates: the public copy has none");
config.expo.updates = {
  url: `https://${o.host}/updates/manifest`,
  codeSigningCertificate: CERT,
  codeSigningMetadata: { keyid: KEY_ID, alg: ALG },
};
writeFileSync(appPath, JSON.stringify(config, null, 2) + "\n");
const pem = readFileSync(o.certificate, "utf8");
if (!pem.includes("-----BEGIN CERTIFICATE-----")) throw new Error("--certificate is not a PEM certificate");
mkdirSync(join(here, "certs"), { recursive: true });
writeFileSync(join(here, CERT), pem);
// Without it the runtime would count eas.json, package.json's scripts and
// the EAS project fields, which differ between the two copies.
if (!existsSync(join(here, "fingerprint.config.js"))) throw new Error("fingerprint.config.js is missing");
console.log(`overlay: ${o["app-id"]}, updates from https://${o.host}/updates/manifest`);
