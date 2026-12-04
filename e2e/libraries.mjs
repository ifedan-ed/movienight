// Movie Night's own media libraries on a fresh install with no Jellyfin
// (E2E_SUITE=libraries e2e/run.sh): an admin adds a library on the clips
// run.sh made, the scan finds them, the titles show on Home, and they play
// as the file itself, remuxed and transcoded, with another audio track,
// subtitles, a seek, resume and the watch recorded at the end, and a lower
// quality picked mid-film. Chromium on a desktop and as an Android phone.
//
// E2E_MEDIA_DIRECT=1 (run.sh's second run): the server's MEDIA_PUBLIC_URL is
// the media service's own port, another origin, so the file, HLS and the
// subtitles come from there across origins and nothing of a library file
// passes through the API's stream route.
import { createRequire } from "module";

const require = createRequire(import.meta.url);
const { chromium, devices } = require("playwright");
const BASE = process.argv[2] || "http://127.0.0.1:8139";
const FOLDER = process.argv[3] || "/media/lib";
const SHOTS = process.env.E2E_SHOTS || "";
const DIRECT = process.env.E2E_MEDIA_DIRECT === "1";
const SITE = new URL(BASE).origin;
const SIGN_IN = { "x-dev-user": "owner" };
// Where a library play's bytes come from: the media service's origin in
// direct mode (learnt from the first watch answer), else this site.
let streamOrigin = DIRECT ? null : SITE;
const streamPrefix = () => (DIRECT ? `${streamOrigin}/stream/` : `${SITE}/api/v1/stream/`);

let failures = 0;
let current = null;

async function step(name, fn) {
  try {
    await fn();
    console.log(`  ok   ${name}`);
  } catch (e) {
    failures += 1;
    console.log(`  FAIL ${name}: ${e.message.split("\n")[0]}`);
    if (SHOTS && current) await current.screenshot({ path: `${SHOTS}/libraries-fail-${failures}.png` }).catch(() => {});
  }
}

function expect(cond, message) {
  if (!cond) throw new Error(message);
}

async function until(page, what, test, ms = 20000) {
  const end = Date.now() + ms;
  while (Date.now() < end) {
    const v = await test();
    if (v) return v;
    await page.waitForTimeout(150);
  }
  throw new Error(`timed out: ${what}`);
}

// mdhdTimescale is the first track's timescale in an fMP4 init segment;
// tfdt is the first fragment's decode time in a media segment (in that
// timescale). Enough of ISO BMFF to read a segment's own clock.
function mdhdTimescale(buf) {
  const i = buf.indexOf("mdhd");
  return buf[i + 4] === 1 ? buf.readUInt32BE(i + 24) : buf.readUInt32BE(i + 16);
}

function tfdt(buf) {
  const i = buf.indexOf("tfdt");
  return buf[i + 4] === 1 ? Number(buf.readBigUInt64BE(i + 8)) : buf.readUInt32BE(i + 8);
}

const video = (page, js, arg) => page.locator("video.pl-video").evaluate(js, arg);
const at = (page) => video(page, (v) => v.currentTime);

async function pick(page, control, label) {
  if (await page.locator(".pl-menu").isVisible()) await page.keyboard.press("Escape");
  await page.locator(`.pl-btn[aria-label="${control}"]`).click();
  const esc = label.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
  await page.locator(".pl-mi").filter({ has: page.locator("span", { hasText: new RegExp(`^${esc}$`) }) }).click();
}

// play opens a title, presses Play (a library-only title goes straight to
// the player) and returns the watch answer.
async function play(page, id) {
  await page.goto(`${BASE}/title/movie/${id}`, { waitUntil: "networkidle" });
  const answer = page.waitForResponse((r) => r.url().endsWith(`/title/movie/${id}/watch`) && r.request().method() === "POST");
  await page.locator(".d-primary .btn-play").click();
  const w = await (await answer).json();
  const origin = new URL(w.url, BASE).origin;
  if (DIRECT) {
    expect(origin !== SITE, `the stream is on the site: ${w.url}`);
    streamOrigin = streamOrigin || origin;
  }
  expect(new URL(w.url, BASE).href.startsWith(streamPrefix()),
    `the stream is not where it should be: ${w.url}`);
  await page.waitForSelector("video.pl-video", { timeout: 10000 });
  // A film left part way before (the phone's run comes after the
  // desktop's, on the same account) asks first; the player puts the
  // prompt up with the video element, so one look is enough.
  const resume = page.locator(".pl-resume button", { hasText: "Start over" });
  if (await resume.isVisible().catch(() => false)) await resume.click();
  // Started by play() rather than a click on the big button: a click
  // toggles, so one landing as playback starts by itself paused it again.
  await until(page, "playing", async () => {
    if (await video(page, (v) => v.paused)) await video(page, (v) => v.play()).catch(() => {});
    return (await at(page)) > 1;
  }, 30000);
  return w;
}

async function admin(page, ctx, name) {
  await step("an admin adds two libraries", async () => {
    await page.goto(`${BASE}/profile`, { waitUntil: "networkidle" });
    expect(await page.locator("a.trow[href='/settings/jellyfin']").count() === 0, "Jellyfin is offered on an install without it");
    await page.locator("a.trow[href='/settings/libraries']").click();
    await page.waitForSelector("button:has-text('Add library')");
    const existing = await page.locator("section.lib").count();
    if (existing === 0) {
      if (SHOTS) await page.screenshot({ path: `${SHOTS}/${name}-libraries-empty.png` });
      for (const [title, kind, dir] of [["Films", null, "Films"], ["Shows", "Shows", "Shows"]]) {
        await page.locator("button", { hasText: "Add library" }).click();
        await page.locator(".sheet input[aria-label='Name']").fill(title);
        if (kind) await page.locator(".sheet .chip", { hasText: kind }).click();
        await page.locator(".sheet textarea").fill(`${FOLDER}/${dir}`);
        if (SHOTS && kind) await page.screenshot({ path: `${SHOTS}/${name}-libraries-add.png` });
        await page.locator(".sheet button", { hasText: /^Add$/ }).click();
        await page.waitForSelector(`section.lib h2:has-text('${title}')`);
      }
    }
  });

  await step("the scan finds the files, and the one that isn't a video", async () => {
    await until(page, "scanned", async () => {
      const r = await (await ctx.request.get(`${BASE}/api/v1/libraries`, { headers: SIGN_IN })).json();
      return r.libraries.length === 2 && r.libraries.every((l) => !l.scan && l.scanned_at) && r.libraries;
    }, 60000);
    await page.reload({ waitUntil: "networkidle" });
    const films = page.locator("section.lib", { hasText: "Films" });
    await films.locator(".soft", { hasText: "4 films" }).waitFor({ timeout: 5000 });
    await films.locator(".lib-toggle").click();
    await films.locator(".lib-file", { hasText: "Broken.mkv" }).waitFor({ timeout: 5000 });
    if (SHOTS) await page.screenshot({ path: `${SHOTS}/${name}-libraries.png`, fullPage: true });
  });

  await step("Scan now shows its progress and finishes", async () => {
    const films = page.locator("section.lib", { hasText: "Films" });
    await films.locator("button", { hasText: "Scan now" }).click();
    await until(page, "scan done", async () => {
      const r = await (await ctx.request.get(`${BASE}/api/v1/libraries`, { headers: SIGN_IN })).json();
      return r.libraries.every((l) => !l.scan);
    }, 30000);
  });
}

async function member(page, name) {
  const reqs = [];
  page.on("request", (r) => reqs.push(r.url()));
  const wake = () => page.locator(".pl").hover({ position: { x: 40, y: 40 } }).catch(() => {});

  await step("Home shows the library's titles", async () => {
    await page.goto(`${BASE}/`, { waitUntil: "networkidle" });
    await page.waitForSelector("section.row .card", { timeout: 15000 });
    const text = await page.locator("main, #view").first().innerText();
    expect(/Movie 605/.test(text) || /Movie 603/.test(text), "no library title on Home");
  });

  await step("an MP4 plays as the file itself", async () => {
    const w = await play(page, 603);
    expect(w.mode === "direct" && w.source === "library", `mode ${w.mode} source ${w.source}`);
    expect(reqs.some((u) => u.startsWith(streamPrefix()) && /\/stream\.mp4$/.test(u)), "the file was not asked for");
  });

  await step("Matroska with H.264 is remuxed to HLS", async () => {
    const w = await play(page, 604);
    expect(w.mode === "hls", `mode ${w.mode}`);
    expect(reqs.some((u) => u.startsWith(streamPrefix()) && /\/hls\/\d+\.m4s$/.test(u)), "no HLS segment");
  });

  let w605;
  await step("HEVC is transcoded, with chapters as Skip buttons", async () => {
    w605 = await play(page, 605);
    expect(w605.mode === "hls" && w605.segments.some((s) => s.kind === "intro"), `mode ${w605.mode} segments ${JSON.stringify(w605.segments)}`);
    await page.keyboard.press("Escape");
  });

  await step("subtitles show, embedded and the file beside it", async () => {
    await pick(page, "Subtitles", "English");
    await page.waitForSelector(".pl-cue:has-text('Hello there')", { timeout: 8000 });
    await pick(page, "Subtitles", "German");
    await page.waitForSelector(".pl-cue:has-text('Guten Tag')", { timeout: 8000 });
    await page.keyboard.press("Escape");
    expect(reqs.some((u) => u.startsWith(streamPrefix()) && /\/subtitles\/\d+\.vtt\?name=/.test(u)), "the file beside it wasn't fetched from the stream's origin");
  });

  // The styled track is drawn by JASSUB in a worker, which fetches the
  // ASS itself (its own CSP must allow the media origin).
  await step("the styled subtitle loads", async () => {
    const ass = page.waitForResponse((r) => r.url().startsWith(streamPrefix()) && /\/subtitles\/\d+\.ass$/.test(r.url()), { timeout: 10000 });
    ass.catch(() => {}); // failing the step, not the run, when it never comes
    await pick(page, "Subtitles", "English · Styled");
    const r = await ass;
    expect(r.status() === 200, `ASS answered ${r.status()}`);
    await page.waitForSelector(".pl canvas", { timeout: 8000 });
    await pick(page, "Subtitles", "Off");
    await page.keyboard.press("Escape");
  });

  // Search online for a library file: its moviehash is read from the media
  // service, so the fake site's hash-matched subtitle comes first. Picking
  // it shows its lines; it is removed again so the next browser starts
  // from none.
  await step("Search online finds the library file's subtitle and shows it", async () => {
    await wake();
    await page.locator(`.pl-btn[aria-label="Subtitles"]`).click();
    await page.locator(".pl-find").click();
    await page.waitForSelector(".pl-res", { timeout: 15000 });
    expect(await page.locator(".pl-res").first().locator(".pl-tag.match").count() === 1, "the file's own subtitle is not first");
    if (SHOTS) await page.screenshot({ path: `${SHOTS}/${name}-library-search-online.png` });
    await page.locator(".pl-res").first().click();
    await page.waitForSelector(".pl-menu", { state: "hidden" });
    await video(page, (v) => { v.currentTime = 2; });
    await page.waitForSelector(".pl-cue:has-text('Online hello')", { timeout: 10000 });
    await wake();
    await page.locator(`.pl-btn[aria-label="Subtitles"]`).click();
    await page.locator(`.pl-x[aria-label="Remove English · OpenSubtitles"]`).click();
    await until(page, "the track removed", async () => (await page.locator(".pl-mi", { hasText: "OpenSubtitles" }).count()) === 0, 5000);
    await page.keyboard.press("Escape");
    if (await video(page, (v) => v.paused)) await video(page, (v) => v.play());
  });

  await step("another audio track carries on from the same second", async () => {
    const from = await at(page);
    const answer = page.waitForResponse((r) => r.url().endsWith("/title/movie/605/watch"));
    await pick(page, "Audio", "German · Surround · 5.1");
    const w = await (await answer).json();
    expect(w.audio_index === 2 && w.play_id === w605.play_id, `audio ${w.audio_index}`);
    await until(page, "playing again", async () => !(await video(page, (v) => v.paused)) && (await at(page)) > from + 0.3, 30000);
    await wake();
    if (SHOTS) await page.screenshot({ path: `${SHOTS}/${name}-library-player.png` });
  });

  await step("a seek far ahead plays from there", async () => {
    await video(page, (v) => { v.currentTime = 40; });
    await until(page, "at 40 s", async () => (await at(page)) >= 40 && !(await video(page, (v) => v.paused)), 30000);
  });

  await step("leaving keeps the place; the next play offers to resume", async () => {
    await video(page, (v) => v.pause());
    const stopped = page.waitForResponse((r) => r.url().endsWith("/api/v1/watch/report") && r.request().postData().includes('"stop"'));
    // Failing a step, not the whole run, when the stop never comes.
    stopped.catch(() => {});
    await wake();
    await page.locator(".pl-top .pl-btn[aria-label='Back']").click();
    await stopped;
    await page.waitForSelector(".d-primary .btn-play", { timeout: 10000 });
    await page.locator(".d-primary .btn-play").click();
    const resume = page.locator(".pl-resume button", { hasText: /Resume from 0:4/ });
    await resume.waitFor({ timeout: 10000 });
    if (SHOTS) await page.screenshot({ path: `${SHOTS}/${name}-library-resume.png` });
    await resume.click();
    await until(page, "resumed", async () => (await at(page)) >= 39, 30000);
  });

  await step("playing into the credits records the watch", async () => {
    if (await video(page, (v) => v.paused)) await video(page, (v) => v.play());
    await video(page, (v) => { v.currentTime = 56; });
    await page.waitForSelector(".toast:has-text('Marked Movie 605 as watched')", { timeout: 30000 });
  });

  // Up next for someone with no Jellyfin at all: a library film left half
  // way is on Home with its progress bar (Movie Night's own records).
  await step("a film left part way is in Up next on Home, with its progress", async () => {
    await play(page, 604);
    await video(page, (v) => { v.currentTime = 30; });
    await until(page, "at 30 s", async () => (await at(page)) >= 30 && !(await video(page, (v) => v.paused)), 30000);
    await video(page, (v) => v.pause());
    const stopped = page.waitForResponse((r) => r.url().endsWith("/api/v1/watch/report") && r.request().postData().includes('"stop"'));
    stopped.catch(() => {});
    await wake();
    await page.locator(".pl-top .pl-btn[aria-label='Back']").click();
    await stopped;
    if (name === "phone") await page.setViewportSize({ width: 390, height: 844 });
    await page.goto(`${BASE}/`, { waitUntil: "networkidle" });
    const card = page.locator('section.row a.lcard[data-key="movie:604"]');
    await card.waitFor({ timeout: 10000 });
    const row = await card.evaluate((el) => el.closest("section.row").querySelector(".row-title").textContent);
    expect(row === "Up next", `the card is in "${row}"`);
    const bar = await card.locator(".bar i").evaluate((el) => parseFloat(el.style.width));
    expect(bar >= 40 && bar <= 60, `progress bar at ${bar} %`);
    if (SHOTS) {
      await card.evaluate((el) => el.scrollIntoView({ block: "center" }));
      await page.screenshot({ path: `${SHOTS}/${name}-up-next.png` });
    }
    if (name === "phone") await page.setViewportSize(devices["Pixel 7"].viewport);
  });

  // A resume of a remuxed film whose keyframes are 4 s apart, against the
  // HLS segments' 2: a remux cuts only at keyframes, so the media service
  // lists each segment from the keyframe it begins at, and a run started
  // mid-film must begin its first segment exactly where the playlist says.
  // The subtitles must follow the picture: the line drawn is the one at the
  // frame's own time. That time is read here from the first segment
  // itself (its first decode time), not from the player, and checked
  // against the playlist's own start for that segment.
  await step("after a resume the subtitles keep to the picture", async () => {
    const list = page.waitForResponse((r) => /\/main\.m3u8$/.test(r.url()) && r.status() === 200, { timeout: 30000 });
    const first = page.waitForResponse((r) => /\/hls\/\d+\.m4s$/.test(r.url()) && r.status() === 200, { timeout: 30000 });
    const init = page.waitForResponse((r) => /\/hls\/init\.mp4$/.test(r.url()) && r.status() === 200, { timeout: 30000 });
    list.catch(() => {}); first.catch(() => {}); init.catch(() => {});
    await page.goto(`${BASE}/title/movie/604`, { waitUntil: "networkidle" });
    await page.locator(".d-primary .btn-play").click();
    await page.locator(".pl-resume button", { hasText: /Resume from 0:3/ }).click();
    const seg = await first;
    const n = Number(seg.url().match(/\/hls\/(\d+)\.m4s$/)[1]);
    // Where the playlist says segment n begins: the lengths before it.
    const lengths = [...(await (await list).text()).matchAll(/#EXTINF:([\d.]+),/g)].map((m) => Number(m[1]));
    const listed = lengths.slice(0, n).reduce((a, b) => a + b, 0);
    const ts = mdhdTimescale(await (await init).body());
    const shift = tfdt(await seg.body()) / ts - listed;
    expect(n > 0 && Math.abs(shift) < 0.05, `segment ${n} begins ${shift.toFixed(3)} s from where the playlist says (${listed.toFixed(3)} s)`);
    await until(page, "playing", async () => !(await video(page, (v) => v.paused)) && (await at(page)) > 0, 30000);
    await pick(page, "Subtitles", "English");
    await page.keyboard.press("Escape");
    // Paused where the picture shows 31.5 s of the file, then 45.5 s after a
    // pause and a seek: "Line 31", then "Line 45" (the page's clock would say
    // another second by the shift).
    for (const fileAt of [31.5, 45.5]) {
      await video(page, (v, t) => { v.pause(); v.currentTime = t; }, fileAt - shift);
      await page.waitForTimeout(1500);
      const text = await page.locator(".pl-cue").first().innerText({ timeout: 8000 });
      expect(text.trim() === `Line ${Math.floor(fileAt)}`, `at ${fileAt} s of the file (page ${(fileAt - shift).toFixed(2)} s, shift ${shift.toFixed(3)} s) the line is "${text}"`);
    }
    await wake();
    await page.locator(".pl-top .pl-btn[aria-label='Back']").click();
    await page.waitForSelector(".d-primary .btn-play", { timeout: 10000 });
  });

  // The Quality menu: 480p mid-film restarts the stream from the same
  // second as a transcode whose pictures are 854x480, and the pick is kept
  // for this browser's next play; Original takes it back.
  await step("a lower quality mid-film carries on from the same second, smaller", async () => {
    const w = await play(page, 606);
    expect(w.mode === "hls" && w.quality === "" && w.qualities.map((q) => q.id).join() === "480p",
      `mode ${w.mode} quality ${w.quality} offered ${JSON.stringify(w.qualities)}`);
    await until(page, "the original size", async () => (await video(page, (v) => v.videoHeight)) === 720, 20000);
    await video(page, (v) => { v.currentTime = 20; });
    await until(page, "at 20 s", async () => (await at(page)) >= 20.5 && !(await video(page, (v) => v.paused)), 30000);
    if (SHOTS) {
      // The menu at the two widths asked for: a desktop popover at 1280
      // and a phone's sheet at 390.
      if (name === "phone") await page.setViewportSize({ width: 390, height: 844 });
      await wake();
      await page.locator(`.pl-btn[aria-label="Settings"]`).click();
      await page.waitForSelector(".pl-mh:has-text('Quality')");
      await page.screenshot({ path: `${SHOTS}/${name}-quality-menu.png` });
      await page.keyboard.press("Escape");
    }
    const from = await at(page);
    const mark = reqs.length;
    const answer = page.waitForResponse((r) => r.url().endsWith("/title/movie/606/watch"));
    await pick(page, "Settings", "480p");
    const w2 = await (await answer).json();
    expect(w2.quality === "480p" && w2.play_id === w.play_id && w2.ticket !== w.ticket, `switch ${JSON.stringify(w2).slice(0, 200)}`);
    await until(page, "playing at 480p", async () => !(await video(page, (v) => v.paused)) &&
      (await video(page, (v) => v.videoHeight)) === 480 && (await video(page, (v) => v.videoWidth)) === 854, 40000);
    const now = await at(page);
    expect(now >= from - 0.5 && now < from + 15, `went on at ${now}, was at ${from}`);
    // The pictures come from the new stream's own segments (its ticket).
    expect(reqs.slice(mark).some((u) => /\/hls\/\d+\.m4s$/.test(u) && u.includes(`/${w2.ticket}/`)), "no segment of the new stream");
    if (SHOTS) {
      // The menu stays open after a pick; it is opened only if not.
      await wake();
      if (!(await page.locator(".pl-menu").isVisible())) await page.locator(`.pl-btn[aria-label="Settings"]`).click();
      await page.screenshot({ path: `${SHOTS}/${name}-quality-480p.png` });
      await page.keyboard.press("Escape");
      if (name === "phone") await page.setViewportSize(devices["Pixel 7"].viewport);
    }
    expect(await page.evaluate(() => localStorage.getItem("mn:quality")) === '"480p"', "the pick is not kept");
    // The next play of the film starts at the kept quality.
    await video(page, (v) => v.pause());
    await wake();
    await page.locator(".pl-top .pl-btn[aria-label='Back']").click();
    const again = await play(page, 606);
    expect(again.quality === "480p", `the next play is at ${again.quality || "Original"}`);
    const back = page.waitForResponse((r) => r.url().endsWith("/title/movie/606/watch"));
    await pick(page, "Settings", "Original");
    expect((await (await back).json()).quality === "", "Original was not taken");
    await until(page, "the original size again", async () => (await video(page, (v) => v.videoHeight)) === 720, 40000);
    expect(await page.evaluate(() => localStorage.getItem("mn:quality")) === null, "Original is still a kept pick");
    await page.keyboard.press("Escape");
  });

  if (DIRECT) {
    await step("no library bytes went through the API", async () => {
      const through = reqs.filter((u) => u.startsWith(`${SITE}/api/v1/stream/`));
      expect(through.length === 0, `${through.length} through the API, e.g. ${through[0]}`);
      expect(reqs.some((u) => u.startsWith(streamPrefix())), "nothing from the media service");
    });
  }
}

async function browserRun(name, device) {
  console.log(`${name}:`);
  const browser = await chromium.launch();
  // Signed in by the dev header on the site's own requests only: as
  // extraHTTPHeaders it would go to the media service's origin too and
  // make every stream request a preflight no real browser sends. The
  // service worker is kept out, so every request passes the route.
  const ctx = await browser.newContext({ ...device, serviceWorkers: "block" });
  await ctx.route((u) => u.origin === SITE, (route) => route.continue({ headers: { ...route.request().headers(), ...SIGN_IN } }));
  const page = await ctx.newPage();
  current = page;
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  // A request the site's CSP or the media service's CORS refuses shows
  // only as a console error: those fail the run.
  const refused = [];
  // A failing stream request is printed: it is what explains a play that
  // doesn't start.
  page.on("response", (r) => {
    if (r.status() >= 400 && (r.url().includes("/api/v1/") || r.url().includes("/stream/"))) {
      console.log(`       ${r.status()} ${r.request().method()} ${r.url().replace(/stream\/[^/]+/, "stream/…")}`);
    }
  });
  page.on("console", (m) => {
    if (m.type() !== "error") return;
    // Tickets are long: shortened, so the reason after them shows.
    const text = m.text().replace(/stream\/[^/]+/g, "stream/…").slice(0, 400);
    console.log(`       console: ${text}`);
    if (/Content Security Policy|CORS|Access-Control/i.test(text)) refused.push(text);
  });
  await admin(page, ctx, name);
  await member(page, name);
  await step("no script errors", async () => { expect(errors.length === 0, errors.join(" | ")); });
  await step("nothing refused by CSP or CORS", async () => { expect(refused.length === 0, refused.join(" | ")); });
  await browser.close();
}

await browserRun("desktop", { viewport: { width: 1280, height: 800 } });
await browserRun("phone", devices["Pixel 7"]);
console.log(failures ? `${failures} FAILED` : "all passed");
process.exit(failures ? 1 : 0);
