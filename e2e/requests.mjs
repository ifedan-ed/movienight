// Requests in the browser, sent for real to the fake Radarr and Sonarr
// (e2e_serve_test.go, E2E_REQUESTS=1): a film's Request button goes to
// Requested, then Downloading as its release shows in Radarr's queue, then
// Available once Radarr has the file and Play once the library has it,
// while the page polls; the Requests page lists it as the person's own, in the library. A season of a show is
// requested from its season page and reads Requested, and a single episode
// of another season is requested from its own row. A desktop (Chromium,
// 1280 wide) and an iPhone (WebKit, 390 wide), each with its own titles.
// Run with E2E_SUITE=requests e2e/run.sh; E2E_SHOTS=<folder> keeps the
// screenshots.
import { createRequire } from "module";

const require = createRequire(import.meta.url);
const { webkit, chromium, devices } = require("playwright");
const BASE = process.argv[2] || "http://127.0.0.1:8139";
const SHOTS = process.env.E2E_SHOTS || "";

let failures = 0;
let current = null;

async function step(name, fn) {
  try {
    await fn();
    console.log(`  ok   ${name}`);
  } catch (e) {
    failures += 1;
    console.log(`  FAIL ${name}: ${e.message.split("\n")[0]}`);
    if (SHOTS && current) await current.screenshot({ path: `${SHOTS}/fail-requests-${failures}.png` }).catch(() => {});
  }
}

function expect(cond, message) {
  if (!cond) throw new Error(message);
}

// el: scrolled to the middle first (the tab bar floats over the bottom).
const shot = async (page, file, el = null) => {
  if (SHOTS) {
    if (el) await el.evaluate((n) => n.scrollIntoView({ block: "center" }));
    await page.waitForTimeout(300); // the toast and the fill settle
    await page.screenshot({ path: `${SHOTS}/${file}.png` });
    // The element alone too: the docs show the button's states from these.
    if (el) await el.screenshot({ path: `${SHOTS}/${file}-part.png` });
  }
};

// film: the TMDB id this run requests; show: the show whose season 2 it asks for.
async function run(name, browserType, device, film, show) {
  console.log(`${name}:`);
  const browser = await browserType.launch();
  const ctx = await browser.newContext({ ...device, timezoneId: "Europe/Berlin", extraHTTPHeaders: { "X-Dev-User": `e2e-req-${name}` } });
  const page = await ctx.newPage();
  current = page;
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  const button = page.locator(`[data-poll='movie:${film}']`);

  await step("a film nobody has offers Request", async () => {
    await page.goto(`${BASE}/title/movie/${film}`, { waitUntil: "networkidle" });
    await button.locator(".btn-request", { hasText: "Request" }).waitFor({ timeout: 10000 });
    await shot(page, `${name}-1-request`, button);
  });

  await step("Request sends it to Radarr and the button reads Requested", async () => {
    const [res] = await Promise.all([
      page.waitForResponse((r) => r.url().endsWith(`/api/v1/title/movie/${film}/request`) && r.request().method() === "POST"),
      button.locator(".btn-request").click(),
    ]);
    const body = await res.json();
    expect(res.status() === 200 && body.already === false && body.state.request === "pending", `answered ${res.status()} ${JSON.stringify(body)}`);
    await button.locator(".btn-status", { hasText: "Requested" }).waitFor({ timeout: 5000 });
    expect((await button.innerText()).includes("waiting for a release"), `the button says ${await button.innerText()}`);
    await shot(page, `${name}-2-requested`, button);
  });

  await step("the release shows in Radarr's queue: Downloading with how far", async () => {
    await button.locator(".btn-status", { hasText: "Downloading 40%" }).waitFor({ timeout: 25000 });
    expect(await button.locator("i.fill").count() === 1, "no progress bar in the button");
    await shot(page, `${name}-3-downloading`, button);
  });

  // Radarr has the file before the library does: the worker's arr-imports
  // job (run every 2 s by the e2e server) syncs Jellyfin's library, and the
  // open page, still asking every 15 s, turns to Play without a reload.
  // Once it plays, it stops asking.
  let polls = 0;
  page.on("request", (r) => { if (r.url().includes(`/title/movie/${film}/status`)) polls += 1; });
  await step("Radarr has the file: Available, then Play once the library has it", async () => {
    await button.locator(".btn-status, .btn-play").filter({ hasText: /Available|Play/ }).first().waitFor({ timeout: 40000 });
    await shot(page, `${name}-4-available`, button);
    await button.locator(".btn-play", { hasText: "Play" }).waitFor({ timeout: 25000 });
    await shot(page, `${name}-4b-play`, button);
  });

  await step("the page stops asking once it plays", async () => {
    const before = polls;
    await page.waitForTimeout(17000);
    expect(polls === before, `still polling: ${polls - before} more status calls`);
  });

  await step("the Requests page lists it as yours, in the library", async () => {
    await page.goto(`${BASE}/requests`, { waitUntil: "networkidle" });
    const row = page.locator("a.trow", { hasText: `Movie ${film}` });
    await row.waitFor({ timeout: 10000 });
    const text = await row.innerText();
    expect(text.includes("In your library") && text.includes("asked"), `the row says ${text}`);
    await shot(page, `${name}-5-requests`);
  });

  await step("a season of a show is requested from its season page", async () => {
    await page.goto(`${BASE}/title/tv/${show}/season/2`, { waitUntil: "networkidle" });
    const chip = page.locator("button.chip", { hasText: "Request season 2" });
    await chip.waitFor({ timeout: 10000 });
    const [req] = await Promise.all([
      page.waitForRequest((r) => r.url().endsWith(`/api/v1/title/tv/${show}/request`) && r.method() === "POST"),
      chip.click(),
    ]);
    expect(JSON.stringify(req.postDataJSON()) === JSON.stringify({ seasons: [2] }), `asked for ${req.postData()}`);
    // The season's chip, and every episode of it, read Requested.
    const chipDone = page.locator(".season-tools span.chip.on", { hasText: "Requested" });
    await chipDone.waitFor({ timeout: 5000 });
    expect(await page.locator(".ep button.ep-req").count() === 0, "an episode still offers Request after its season was asked for");
    await shot(page, `${name}-6-season`, chipDone);
    // The show's page reads the show's status from Sonarr.
    await page.goto(`${BASE}/title/tv/${show}`, { waitUntil: "networkidle" });
    await shot(page, `${name}-7-show`, page.locator(`[data-poll='tv:${show}']`));
  });

  await step("one episode is requested on its own from its season page", async () => {
    await page.goto(`${BASE}/title/tv/${show}/season/1`, { waitUntil: "networkidle" });
    const row = page.locator("#e3");
    const btn = row.locator("button.ep-req", { hasText: "Request" });
    await btn.waitFor({ timeout: 10000 });
    const [req, res] = await Promise.all([
      page.waitForRequest((r) => r.url().endsWith(`/api/v1/title/tv/${show}/request`) && r.method() === "POST"),
      page.waitForResponse((r) => r.url().endsWith(`/api/v1/title/tv/${show}/request`) && r.request().method() === "POST"),
      btn.click(),
    ]);
    expect(JSON.stringify(req.postDataJSON()) === JSON.stringify({ episodes: [{ season: 1, episode: 3 }] }), `asked for ${req.postData()}`);
    const body = await res.json();
    expect(body.already === false && body.episodes[0].request === "pending", `answered ${JSON.stringify(body)}`);
    // The row reads how far it is; the opened summary was not toggled.
    await row.locator(".ep-req", { hasText: /Requested|Downloading/ }).waitFor({ timeout: 5000 });
    expect(!(await row.evaluate((n) => n.classList.contains("open"))), "the tap opened the episode");
    // The others, and the rest of the season, can still be asked for.
    expect(await page.locator("#e4 button.ep-req").count() === 1, "episode 4 lost its Request");
    await page.locator("button.chip", { hasText: "Request season 1" }).waitFor({ timeout: 5000 });
    await shot(page, `${name}-6b-episode`, row);
  });

  await step("no horizontal scroll and no script errors", async () => {
    const wide = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);
    expect(wide <= 0, `the page is ${wide}px wider than the screen`);
    expect(errors.length === 0, errors.join(" | "));
  });
  await browser.close();
}

await run("desktop", chromium, { viewport: { width: 1280, height: 800 } }, 550, 1401);
await run("phone", webkit, devices["iPhone 13"], 551, 1402);
console.log(failures ? `${failures} FAILED` : "all passed");
process.exit(failures ? 1 : 0);
