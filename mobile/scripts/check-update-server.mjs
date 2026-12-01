#!/usr/bin/env node
// Checks an update server from the outside, as a phone would, with nothing
// but Node's own HTTP, multipart reading, zlib and crypto: an
// implementation apart from the server's Go code, so a mistake in one is
// not hidden by the same mistake in the other.
//
//   node scripts/check-update-server.mjs --url https://movienight.example.com \
//     --certificate certs/updates-certificate.crt --keyid main \
//     --platform android --channel production --runtime <fingerprint> [--expect update|directive|none]
//
// It asks for the newest update with the headers expo-updates sends, and
// checks: the protocol headers; the multipart body and its one part; the
// expo-signature over the part's exact bytes with the certificate's key
// (RSA-SHA256, the key id the app has); for a manifest, its fields and
// every asset (status, type, cache headers, Brotli and gzip, and the
// SHA-256 the manifest names); then that a phone already on that update,
// and one on another runtime, get 204. Exit 0 when all hold, 1 otherwise,
// with one line per check.
import { X509Certificate, createHash, verify } from "node:crypto";
import { readFileSync } from "node:fs";
import { brotliDecompressSync, gunzipSync } from "node:zlib";
import { parseArgs } from "node:util";
import http from "node:http";
import https from "node:https";

const { values: o } = parseArgs({
  options: {
    url: { type: "string" },
    certificate: { type: "string" },
    keyid: { type: "string" },
    platform: { type: "string" },
    channel: { type: "string" },
    runtime: { type: "string" },
    expect: { type: "string", default: "update" },
  },
});
for (const k of ["url", "certificate", "keyid", "platform", "channel", "runtime"]) {
  if (!o[k]) {
    console.error(`--${k} is required (see the top of this file)`);
    process.exit(2);
  }
}
const base = o.url.replace(/\/+$/, "");
const cert = new X509Certificate(readFileSync(o.certificate));
let failed = 0;
const check = (ok, what) => {
  console.log(`${ok ? "ok  " : "FAIL"} ${what}`);
  if (!ok) failed++;
  return ok;
};

async function ask(extra = {}) {
  const headers = {
    accept: "multipart/mixed,application/expo+json,application/json",
    "expo-platform": o.platform,
    "expo-protocol-version": "1",
    "expo-runtime-version": o.runtime,
    "expo-channel-name": o.channel,
    "expo-expect-signature": `sig, keyid="${o.keyid}", alg="rsa-v1_5-sha256"`,
    ...extra,
  };
  const res = await fetch(base + "/updates/manifest", { headers });
  return { res, body: Buffer.from(await res.arrayBuffer()) };
}

// One GET without any decoding (fetch() would undo the compression and
// hide what the server sent): status, headers and the bytes on the wire.
function rawGet(url, headers) {
  const mod = url.startsWith("https:") ? https : http;
  return new Promise((resolve, reject) => {
    mod.get(url, { headers }, (r) => {
      const chunks = [];
      r.on("data", (c) => chunks.push(c));
      r.on("end", () => resolve({ status: r.statusCode, headers: r.headers, body: Buffer.concat(chunks) }));
      r.on("error", reject);
    }).on("error", reject);
  });
}

// A minimal RFC 2046 reader: the parts between the boundary lines, each
// with its header lines (names kept as sent) and its exact body bytes.
function parts(body, boundary) {
  const delim = Buffer.from(`--${boundary}`);
  const out = [];
  let at = body.indexOf(delim);
  while (at !== -1) {
    const start = at + delim.length;
    if (body.subarray(start, start + 2).toString() === "--") break;
    const next = body.indexOf(delim, start);
    if (next === -1) break;
    // Between the CRLF after the boundary and the CRLF before the next one.
    const chunk = body.subarray(start + 2, next - 2);
    const split = chunk.indexOf("\r\n\r\n");
    const headers = {};
    for (const line of chunk.subarray(0, split).toString().split("\r\n")) {
      const i = line.indexOf(":");
      headers[line.slice(0, i)] = line.slice(i + 1).trim();
    }
    out.push({ headers, body: chunk.subarray(split + 4) });
    at = next;
  }
  return out;
}

// The expo-signature dictionary: sig, keyid and alg, string items.
function signatureFields(h) {
  return Object.fromEntries([...h.matchAll(/(\w+)="([^"]*)"/g)].map((m) => [m[1], m[2]]));
}

const { res, body } = await ask();
check(res.headers.get("expo-protocol-version") === "1", "expo-protocol-version: 1");
check(res.headers.get("expo-sfv-version") === "0", "expo-sfv-version: 0");
check(/max-age=0/.test(res.headers.get("cache-control") ?? ""), `cache-control: ${res.headers.get("cache-control")}`);

if (o.expect === "none") {
  check(res.status === 204, `nothing for this runtime: ${res.status}`);
} else {
  const ctype = res.headers.get("content-type") ?? "";
  const boundary = /boundary="?([^";]+)"?/.exec(ctype)?.[1];
  check(res.status === 200 && ctype.startsWith("multipart/mixed") && !!boundary, `status ${res.status}, ${ctype}`);
  const ps = parts(body, boundary ?? "-");
  check(ps.length === 1, `${ps.length} part(s)`);
  const part = ps[0] ?? { headers: {}, body: Buffer.alloc(0) };
  const name = /name="([^"]+)"/.exec(part.headers["Content-Disposition"] ?? part.headers["content-disposition"] ?? "")?.[1];
  check(name === (o.expect === "directive" ? "directive" : "manifest"), `part name ${name}`);
  check(/^application\/(expo\+)?json/.test(part.headers["Content-Type"] ?? ""), `part type ${part.headers["Content-Type"]}`);
  // Written exactly so: iOS looks the part header up case-sensitively.
  const sigHeader = part.headers["expo-signature"];
  check(!!sigHeader, "part header expo-signature (lowercase)");
  const sig = signatureFields(sigHeader ?? "");
  check(sig.keyid === o.keyid && sig.alg === "rsa-v1_5-sha256", `keyid ${sig.keyid}, alg ${sig.alg}`);
  check(
    !!sig.sig && verify("sha256", part.body, cert.publicKey, Buffer.from(sig.sig, "base64")),
    "signature verifies over the part's bytes with the certificate",
  );
  check(cert.keyUsage === undefined || cert.keyUsage.includes("1.3.6.1.5.5.7.3.3"), "certificate: Code Signing usage");
  const doc = JSON.parse(part.body.toString());

  if (o.expect === "directive") {
    check(doc.type === "rollBackToEmbedded" && !!doc.parameters?.commitTime, `directive ${doc.type}`);
  } else {
    check(/^[0-9a-f-]{36}$/.test(doc.id) && doc.runtimeVersion === o.runtime, `manifest ${doc.id}, runtime ${doc.runtimeVersion}`);
    check(!Number.isNaN(Date.parse(doc.createdAt)) && typeof doc.metadata === "object" && typeof doc.extra === "object", "createdAt, metadata, extra");
    check(doc.launchAsset?.contentType === "application/javascript" && doc.launchAsset.fileExtension === undefined, "launch asset: JavaScript, no extension");
    let bytes = 0;
    for (const a of [doc.launchAsset, ...doc.assets]) {
      if (a !== doc.launchAsset && !a.fileExtension?.startsWith(".")) check(false, `asset ${a.key}: fileExtension`);
      for (const enc of ["br", "gzip", ""]) {
        const r = await rawGet(a.url, enc ? { "accept-encoding": enc } : {});
        const got = r.headers["content-encoding"] ?? "";
        const raw = got === "br" ? brotliDecompressSync(r.body) : got === "gzip" ? gunzipSync(r.body) : r.body;
        const hash = createHash("sha256").update(raw).digest("base64url");
        const ok = r.status === 200 && got === enc && hash === a.hash && r.headers["content-type"] === a.contentType &&
          /immutable/.test(r.headers["cache-control"] ?? "");
        if (!ok) check(false, `asset ${a.key} (${enc || "identity"}): ${r.status}, sent ${got || "identity"}, hash ${hash === a.hash ? "ok" : "wrong"}, ${r.headers["content-type"]}`);
        if (enc === "") bytes += raw.length;
      }
    }
    check(true, `${doc.assets.length + 1} files, ${(bytes / 1e6).toFixed(1)} MB, hashes match in br, gzip and plain`);
    // A phone already on it: nothing to do.
    const again = await ask({ "expo-current-update-id": doc.id });
    check(again.res.status === 204, `already on ${doc.id}: ${again.res.status}`);
  }
}
const other = await ask({ "expo-runtime-version": "no-such-runtime" });
check(other.res.status === 204 && other.res.headers.get("expo-protocol-version") === "1", `another runtime: ${other.res.status}`);
const v0 = await ask({ "expo-protocol-version": "0" });
check(v0.res.status === 406, `protocol 0: ${v0.res.status}`);
process.exit(failed ? 1 : 0);
